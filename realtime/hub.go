// Package realtime 提供进程内发布/订阅中心与实时传输层：
//   - Hub 按主题（public、admin、user:<id>）向订阅者广播事件；
//   - Handler.WS 基于 webmango 的 WebSocket 升级能力提供 /ws 与 /admin/ws；
//   - Handler.Stream 基于 SSE（Server-Sent Events）向浏览器推送公开事件。
//
// 说明：Hub 是单进程内存实现，适用于默认单 HTTP worker 部署；多 worker 场景下
// 各 worker 持有独立 Hub，可通过数据库/外部消息队列再桥接。
package realtime

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 常用主题常量。
const (
	TopicPublic = "public"
	TopicAdmin  = "admin"
	// TopicUserPrefix 是单用户主题前缀，例如 user:42。
	TopicUserPrefix = "user:"
)

// Event 是通过实时通道推送的事件。
type Event struct {
	ID    uint64    `json:"id"`
	Topic string    `json:"topic"`
	Type  string    `json:"type"`
	Data  any       `json:"data,omitempty"`
	Time  time.Time `json:"time"`
}

type subscriber struct {
	topic string
	ch    chan Event
}

// Hub 是线程安全的进程内发布/订阅中心。
type Hub struct {
	mu       sync.RWMutex
	subs     map[*subscriber]struct{}
	nextID   atomic.Uint64
	now      func() time.Time
	closed   bool
	history  []Event
	histSize int
}

// NewHub 创建发布/订阅中心。
func NewHub() *Hub {
	return &Hub{
		subs:     make(map[*subscriber]struct{}),
		now:      time.Now,
		histSize: 20,
	}
}

// SetClock 替换时钟函数（测试用）；传入 nil 恢复系统时钟。
func (h *Hub) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	h.mu.Lock()
	h.now = fn
	h.mu.Unlock()
}

func (h *Hub) clock() time.Time {
	if h.now == nil {
		return time.Now()
	}
	return h.now()
}

// Publish 向指定主题发布事件，返回带自增 ID 的事件；没有订阅者时也返回事件。
func (h *Hub) Publish(topic, eventType string, data any) Event {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		topic = TopicPublic
	}
	eventType = strings.TrimSpace(eventType)
	if eventType == "" {
		eventType = "message"
	}
	ev := Event{
		ID:    h.nextID.Add(1),
		Topic: topic,
		Type:  eventType,
		Data:  data,
		Time:  h.clock(),
	}
	h.mu.RLock()
	for sub := range h.subs {
		if sub.topic != topic {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			// 慢消费者：丢弃本次事件，不阻塞发布方（实时流允许丢帧）。
		}
	}
	h.mu.RUnlock()

	h.mu.Lock()
	if h.histSize > 0 {
		h.history = append(h.history, ev)
		if len(h.history) > h.histSize {
			h.history = h.history[len(h.history)-h.histSize:]
		}
	}
	h.mu.Unlock()
	return ev
}

// Subscribe 订阅主题，返回事件通道与取消函数。
// 取消函数可重复调用；取消后通道被关闭。buffer <= 0 时使用默认缓冲 32。
func (h *Hub) Subscribe(topic string, buffer int) (<-chan Event, func()) {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		topic = TopicPublic
	}
	if buffer <= 0 {
		buffer = 32
	}
	if buffer > 512 {
		buffer = 512
	}
	sub := &subscriber{topic: topic, ch: make(chan Event, buffer)}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(sub.ch)
		return sub.ch, func() {}
	}
	h.subs[sub] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			if _, ok := h.subs[sub]; ok {
				delete(h.subs, sub)
				close(sub.ch)
			}
			h.mu.Unlock()
		})
	}
	return sub.ch, cancel
}

// Count 返回指定主题的订阅者数量；topic 为空时返回全部订阅者数量。
func (h *Hub) Count(topic string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if topic == "" {
		return len(h.subs)
	}
	n := 0
	for sub := range h.subs {
		if sub.topic == topic {
			n++
		}
	}
	return n
}

// History 返回最近发布的若干事件副本（按主题过滤，topic 为空表示全部）。
func (h *Hub) History(topic string) []Event {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Event, 0, len(h.history))
	for _, ev := range h.history {
		if topic == "" || ev.Topic == topic {
			out = append(out, ev)
		}
	}
	return out
}

// Close 关闭全部订阅通道并拒绝新的订阅（用于应用优雅退出）。
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for sub := range h.subs {
		delete(h.subs, sub)
		close(sub.ch)
	}
}
