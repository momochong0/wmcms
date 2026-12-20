package feature_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/realtime"
)

// streamRecorder 是并发安全的 SSE 响应记录器，可在请求仍阻塞时安全读取已写出内容。
type streamRecorder struct {
	mu      sync.Mutex
	header  http.Header
	status  int
	body    bytes.Buffer
	flushed int
}

func newStreamRecorder() *streamRecorder {
	return &streamRecorder{header: http.Header{}}
}

func (s *streamRecorder) Header() http.Header { return s.header }

func (s *streamRecorder) WriteHeader(code int) {
	s.mu.Lock()
	if s.status == 0 {
		s.status = code
	}
	s.mu.Unlock()
}

func (s *streamRecorder) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.body.Write(p)
}

func (s *streamRecorder) Flush() {
	s.mu.Lock()
	s.flushed++
	s.mu.Unlock()
}

func (s *streamRecorder) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.body.String()
}

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待超时: %s", msg)
}

// TestSSEStream 验证公开 SSE 流先发送 connected，再转发 Hub 公开事件，并拒绝非公开频道。
func TestSSEStream(t *testing.T) {
	env := newTestEnv(t, false)

	// SSE 仅支持 public 主题。
	forbidden := env.client().get("/api/v1/stream?topic=admin")
	mustStatus(t, forbidden, http.StatusForbidden)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stream", nil).WithContext(ctx)
	req.Host = "example.com"
	sr := newStreamRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.app.ServeHTTP(sr, req)
	}()

	waitForCondition(t, 3*time.Second, func() bool {
		return strings.Contains(sr.text(), "event: connected")
	}, "SSE connected 事件")
	if ct := sr.header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Errorf("SSE Content-Type = %q, want text/event-stream", ct)
	}
	if cc := sr.header.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Errorf("SSE Cache-Control = %q, want no-cache", cc)
	}

	hub := webman.MustResolve[*realtime.Hub]()
	hub.Publish(realtime.TopicPublic, "article.published", map[string]any{"slug": "sse-demo", "title": "SSE 测试"})

	waitForCondition(t, 3*time.Second, func() bool {
		text := sr.text()
		return strings.Contains(text, "event: article.published") &&
			strings.Contains(text, `"slug":"sse-demo"`) &&
			strings.Contains(text, "data: ")
	}, "SSE 转发 Hub 事件")

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("SSE 请求未在上下文取消后退出")
	}
}

// wsTestConn 是测试用最小 WebSocket 客户端（仅支持读取服务端帧与握手）。
type wsTestConn struct {
	conn net.Conn
	br   *bufio.Reader
}

func (c *wsTestConn) close() { _ = c.conn.Close() }

func dialWS(t *testing.T, addr, path, cookie string) *wsTestConn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("连接测试服务器失败: %v", err)
	}
	const key = "dGhlIHNhbXBsZSBub25jZQ=="
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&b, "Host: %s\r\n", addr)
	b.WriteString("Upgrade: websocket\r\nConnection: Upgrade\r\n")
	fmt.Fprintf(&b, "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", key)
	if cookie != "" {
		fmt.Fprintf(&b, "Cookie: %s\r\n", cookie)
	}
	b.WriteString("\r\n")
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, b.String()); err != nil {
		_ = conn.Close()
		t.Fatalf("发送 WS 握手失败: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		_ = conn.Close()
		t.Fatalf("读取 WS 握手响应失败: %v", err)
	}
	if !strings.Contains(statusLine, " 101 ") {
		tail := readHandshakeTail(br)
		_ = conn.Close()
		t.Fatalf("WS 握手未升级: %q %s", statusLine, tail)
	}
	sawAccept := false
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			t.Fatalf("读取 WS 响应头失败: %v", err)
		}
		if line == "\r\n" || line == "\n" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "sec-websocket-accept:") {
			sawAccept = true
		}
	}
	if !sawAccept {
		_ = conn.Close()
		t.Fatal("WS 响应缺少 Sec-WebSocket-Accept")
	}
	return &wsTestConn{conn: conn, br: br}
}

func readHandshakeTail(br *bufio.Reader) string {
	var sb strings.Builder
	for i := 0; i < 20; i++ {
		line, err := br.ReadString('\n')
		if err != nil {
			break
		}
		sb.WriteString(line)
	}
	return sb.String()
}

// readText 读取服务端下一个文本帧并解析为实时事件。
func (c *wsTestConn) readEvent(t *testing.T) realtime.Event {
	t.Helper()
	var hdr [2]byte
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		t.Fatalf("读取 WS 帧头失败: %v", err)
	}
	if hdr[1]&0x80 != 0 {
		t.Fatal("服务端帧不应设置掩码位")
	}
	op := int(hdr[0] & 0x0f)
	length := int64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			t.Fatalf("读取 WS 扩展长度失败: %v", err)
		}
		length = int64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			t.Fatalf("读取 WS 扩展长度失败: %v", err)
		}
		length = int64(binary.BigEndian.Uint64(ext[:]))
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.br, payload); err != nil {
		t.Fatalf("读取 WS 帧负载失败: %v", err)
	}
	if op != 1 {
		t.Fatalf("期望文本帧(op=1)，得到 op=%d payload=%q", op, string(payload))
	}
	var ev realtime.Event
	if err := json.Unmarshal(payload, &ev); err != nil {
		t.Fatalf("解析 WS 事件 JSON 失败: %v; payload=%s", err, string(payload))
	}
	return ev
}

// TestWebSocketRealtime 验证公开与后台 WebSocket 真实升级、connected 事件与主题广播。
func TestWebSocketRealtime(t *testing.T) {
	env := newTestEnv(t, false)
	hub := webman.MustResolve[*realtime.Hub]()

	srv := httptest.NewServer(env.app)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	// 公开频道：无需登录。
	pub := dialWS(t, addr, "/ws?topic=public", "")
	ev := pub.readEvent(t)
	if ev.Type != "connected" || ev.Topic != realtime.TopicPublic {
		t.Fatalf("公开 WS connected 事件异常: %+v", ev)
	}
	hub.Publish(realtime.TopicPublic, "article.published", map[string]any{"slug": "ws-demo"})
	ev = pub.readEvent(t)
	if ev.Type != "article.published" || ev.Topic != realtime.TopicPublic {
		t.Fatalf("公开 WS 广播事件异常: %+v", ev)
	}
	data, _ := ev.Data.(map[string]any)
	if data["slug"] != "ws-demo" {
		t.Errorf("公开 WS 事件数据异常: %+v", ev.Data)
	}
	pub.close()

	// 管理员登录后升级后台频道。
	admin := env.login("admin@example.com", "admin12345")
	adm := dialWS(t, addr, "/admin/ws?topic=admin", "wmcms_session="+admin.cookies["wmcms_session"])
	defer adm.close()
	ev = adm.readEvent(t)
	if ev.Type != "connected" || ev.Topic != realtime.TopicAdmin {
		t.Fatalf("后台 WS connected 事件异常: %+v", ev)
	}
	hub.Publish(realtime.TopicAdmin, "article.created", map[string]any{"title": "后台通知"})
	ev = adm.readEvent(t)
	if ev.Type != "article.created" || ev.Topic != realtime.TopicAdmin {
		t.Fatalf("后台 WS 广播事件异常: %+v", ev)
	}

	// 用户频道：仅本人可订阅（受保护的 /admin/ws?topic=user:<id>）。
	editor := env.login("editor@example.com", "editor12345")
	edWS := dialWS(t, addr, fmt.Sprintf("/admin/ws?topic=user:%d", env.editorID), "wmcms_session="+editor.cookies["wmcms_session"])
	defer edWS.close()
	ev = edWS.readEvent(t)
	if ev.Type != "connected" || ev.Topic != fmt.Sprintf("user:%d", env.editorID) {
		t.Fatalf("用户 WS connected 事件异常: %+v", ev)
	}
	hub.Publish(fmt.Sprintf("user:%d", env.editorID), "notification.created", map[string]any{"title": "个人通知"})
	ev = edWS.readEvent(t)
	if ev.Type != "notification.created" || ev.Topic != fmt.Sprintf("user:%d", env.editorID) {
		t.Fatalf("用户 WS 广播事件异常: %+v", ev)
	}
}

// TestWebSocketAuthorization 验证 WS 主题鉴权与非法主题拒绝。
func TestWebSocketAuthorization(t *testing.T) {
	env := newTestEnv(t, false)
	editor := env.login("editor@example.com", "editor12345")

	// 未登录访问受保护后台 WS：页面请求重定向登录；JSON 请求返回 401。
	guest := env.client().get("/admin/ws?topic=admin")
	mustStatus(t, guest, http.StatusFound)
	if loc := guest.Header().Get("Location"); !strings.HasPrefix(loc, "/admin/login") {
		t.Errorf("未登录访问后台 WS 应跳转登录，得到 %q", loc)
	}
	guestJSON := env.client().getAccept("/admin/ws?topic=admin", "application/json")
	mustStatus(t, guestJSON, http.StatusUnauthorized)

	// 未登录订阅 public WS 会通过鉴权并尝试升级（ResponseRecorder 不支持 Hijack → 400）。
	mustStatus(t, env.client().get("/ws?topic=public"), http.StatusBadRequest)

	// 未登录订阅用户频道：公开 WS 返回 401；后台 WS 走登录中间件跳转（JSON 请求为 401）。
	mustStatus(t, env.client().get(fmt.Sprintf("/ws?topic=user:%d", env.editorID)), http.StatusUnauthorized)
	adminWSGuest := env.client().get(fmt.Sprintf("/admin/ws?topic=user:%d", env.editorID))
	mustStatus(t, adminWSGuest, http.StatusFound)
	if loc := adminWSGuest.Header().Get("Location"); !strings.HasPrefix(loc, "/admin/login") {
		t.Errorf("未登录访问后台用户 WS 应跳转登录，得到 %q", loc)
	}
	mustStatus(t, env.client().getAccept(fmt.Sprintf("/admin/ws?topic=user:%d", env.editorID), "application/json"), http.StatusUnauthorized)
	mustStatus(t, env.client().get("/ws?topic=invalid-topic"), http.StatusBadRequest)
	mustStatus(t, env.client().get("/ws?topic=user:abc"), http.StatusBadRequest)

	// 编辑（非管理员）不能订阅 admin 主题。
	mustStatus(t, editor.get("/admin/ws?topic=admin"), http.StatusForbidden)
	// 编辑不能订阅他人的用户频道。
	mustStatus(t, editor.get(fmt.Sprintf("/ws?topic=user:%d", env.adminID)), http.StatusForbidden)
	mustStatus(t, editor.get(fmt.Sprintf("/admin/ws?topic=user:%d", env.adminID)), http.StatusForbidden)
	// 编辑订阅自己的用户频道通过鉴权并尝试升级（ResponseRecorder 无 Hijacker → 400）。
	mustStatus(t, editor.get(fmt.Sprintf("/ws?topic=user:%d", env.editorID)), http.StatusBadRequest)
	mustStatus(t, editor.get(fmt.Sprintf("/admin/ws?topic=user:%d", env.editorID)), http.StatusBadRequest)

	// 管理员可订阅 admin 主题（通过鉴权后尝试升级 → 400）。
	admin := env.login("admin@example.com", "admin12345")
	mustStatus(t, admin.get("/admin/ws?topic=admin"), http.StatusBadRequest)
}
