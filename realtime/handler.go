package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/middleware"
)

// Handler 暴露 WebSocket 与 SSE 处理器。
type Handler struct {
	hub       *Hub
	pingEvery time.Duration
	keepAlive time.Duration
}

// NewHandler 创建实时传输处理器。ping/keepAlive <= 0 时使用默认值（30s / 15s）。
func NewHandler(hub *Hub) *Handler {
	if hub == nil {
		panic("realtime: Hub 不能为空")
	}
	return &Handler{hub: hub, pingEvery: 30 * time.Second, keepAlive: 15 * time.Second}
}

// Hub 返回事件中心。
func (h *Handler) Hub() *Hub { return h.hub }

// SetIntervals 调整心跳间隔（测试用）。
func (h *Handler) SetIntervals(ping, keepAlive time.Duration) {
	if ping > 0 {
		h.pingEvery = ping
	}
	if keepAlive > 0 {
		h.keepAlive = keepAlive
	}
}

// authorizeTopic 校验当前请求是否有权订阅主题：
//   - public：所有人可订阅；
//   - admin：必须是已登录管理员；
//   - user:<id>：必须已登录且只能订阅自己的频道。
func (h *Handler) authorizeTopic(c *webman.Context, topic string) error {
	switch {
	case topic == TopicPublic:
		return nil
	case topic == TopicAdmin:
		u := middleware.CurrentUser(c)
		if u == nil {
			return webman.Unauthorized("请先登录")
		}
		if !u.IsAdmin() {
			return webman.Forbidden("需要管理员权限")
		}
		return nil
	case strings.HasPrefix(topic, TopicUserPrefix):
		raw := strings.TrimPrefix(topic, TopicUserPrefix)
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return webman.BadRequest("无效的订阅主题")
		}
		u := middleware.CurrentUser(c)
		if u == nil {
			return webman.Unauthorized("请先登录")
		}
		if u.ID != id {
			return webman.Forbidden("无权订阅该频道")
		}
		return nil
	default:
		return webman.BadRequest("无效的订阅主题")
	}
}

// WS 处理 WebSocket 升级：GET /ws?topic=public 或 /admin/ws?topic=admin|user:<id>。
// 连接建立后先发送一个 connected 事件，随后转发订阅主题的实时事件并定期发送 Ping。
func (h *Handler) WS(c *webman.Context) error {
	topic := strings.TrimSpace(c.Query("topic"))
	if topic == "" {
		topic = TopicPublic
	}
	if err := h.authorizeTopic(c, topic); err != nil {
		return err
	}
	conn, err := c.Hijack()
	if err != nil {
		return webman.BadRequest("当前连接无法升级为 WebSocket")
	}
	defer func() { _ = conn.Close() }()

	ch, cancel := h.hub.Subscribe(topic, 64)
	defer cancel()

	// 读取循环：丢弃客户端消息，检测关闭帧/断开后取消订阅，触发写循环退出。
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()

	if err := conn.WriteJSON(Event{
		ID:    h.hub.nextID.Load(),
		Topic: topic,
		Type:  "connected",
		Data:  map[string]any{"topic": topic, "time": time.Now().Format(time.RFC3339)},
		Time:  time.Now(),
	}); err != nil {
		return nil
	}

	ticker := time.NewTicker(h.pingEvery)
	defer ticker.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if err := conn.WriteJSON(ev); err != nil {
				return nil
			}
		case <-ticker.C:
			if err := conn.WritePing(nil); err != nil {
				return nil
			}
		case <-c.Request.Context().Done():
			return nil
		case <-readDone:
			return nil
		}
	}
}

// Stream 以 SSE 向浏览器推送公开事件：GET /api/v1/stream。
// 连接建立后立即返回 text/event-stream 并发送 connected 事件，随后持续推送。
func (h *Handler) Stream(c *webman.Context) error {
	if topic := strings.TrimSpace(c.Query("topic")); topic != "" && topic != TopicPublic {
		return webman.Forbidden("SSE 仅支持公开频道（public）")
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return webman.InternalError("当前响应不支持流式输出")
	}
	ch, cancel := h.hub.Subscribe(TopicPublic, 64)
	defer cancel()

	c.WithHeader("Cache-Control", "no-cache, no-transform")
	c.WithHeader("X-Accel-Buffering", "no")
	return c.Stream("text/event-stream; charset=utf-8", func(w io.Writer) error {
		flusher.Flush()
		if err := writeSSE(w, 0, "connected", map[string]any{
			"topic": TopicPublic,
			"time":  time.Now().Format(time.RFC3339),
		}); err != nil {
			return nil
		}
		flusher.Flush()

		ticker := time.NewTicker(h.keepAlive)
		defer ticker.Stop()
		ctx := c.Request.Context()
		for {
			select {
			case <-ctx.Done():
				return nil
			case ev, ok := <-ch:
				if !ok {
					return nil
				}
				if err := writeSSE(w, ev.ID, ev.Type, ev); err != nil {
					return nil
				}
				flusher.Flush()
			case <-ticker.C:
				if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
					return nil
				}
				flusher.Flush()
			}
		}
	})
}

func writeSSE(w io.Writer, id uint64, event string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if id > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", id); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "event: %s\n", event); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", raw)
	return err
}

var _ context.Context
