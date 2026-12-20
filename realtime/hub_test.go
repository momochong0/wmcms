package realtime_test

import (
	"testing"
	"time"

	"github.com/momochong0/wmcms/realtime"
)

func TestHubPublishSubscribeAndFiltering(t *testing.T) {
	hub := realtime.NewHub()
	defer hub.Close()

	pub, cancelPub := hub.Subscribe(realtime.TopicPublic, 4)
	defer cancelPub()
	admin, cancelAdmin := hub.Subscribe(realtime.TopicAdmin, 4)
	defer cancelAdmin()

	if hub.Count("") != 2 || hub.Count(realtime.TopicPublic) != 1 || hub.Count(realtime.TopicAdmin) != 1 {
		t.Fatalf("订阅计数异常: all=%d public=%d admin=%d", hub.Count(""), hub.Count(realtime.TopicPublic), hub.Count(realtime.TopicAdmin))
	}

	ev1 := hub.Publish(realtime.TopicPublic, "article.published", map[string]any{"id": 1})
	ev2 := hub.Publish(realtime.TopicAdmin, "notification.created", map[string]any{"id": 2})
	if ev1.ID == 0 || ev2.ID != ev1.ID+1 {
		t.Fatalf("事件 ID 自增异常: %+v %+v", ev1, ev2)
	}
	if ev1.Time.IsZero() {
		t.Fatalf("事件时间不应为零值: %+v", ev1)
	}

	select {
	case got := <-pub:
		if got.ID != ev1.ID || got.Type != "article.published" || got.Topic != realtime.TopicPublic {
			t.Fatalf("public 收到事件异常: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("public 订阅者未收到事件")
	}
	select {
	case got := <-admin:
		if got.ID != ev2.ID || got.Type != "notification.created" {
			t.Fatalf("admin 收到事件异常: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("admin 订阅者未收到事件")
	}
	// 主题隔离：admin 订阅者不应收到 public 事件（上一步已消费 admin 的 ev2）。
	select {
	case got := <-admin:
		t.Fatalf("admin 不应收到其它主题事件: %+v", got)
	default:
	}

	// 取消订阅会关闭通道并从中心移除。
	cancelPub()
	cancelPub() // 幂等
	if _, ok := <-pub; ok {
		t.Fatal("取消订阅后通道应关闭")
	}
	if hub.Count("") != 1 {
		t.Fatalf("取消后订阅数 = %d", hub.Count(""))
	}
}

func TestHubSlowConsumerDropsInsteadOfBlocking(t *testing.T) {
	hub := realtime.NewHub()
	ch, cancel := hub.Subscribe("public", 1)
	defer cancel()

	first := hub.Publish("public", "a", nil)
	second := hub.Publish("public", "b", nil)
	// 缓冲只有 1：second 被丢弃，但 Publish 不应阻塞。
	select {
	case got := <-ch:
		if got.ID != first.ID {
			t.Fatalf("应收到第一条事件，得到 %+v", got)
		}
	default:
		t.Fatal("第一条事件应已入队")
	}
	select {
	case got := <-ch:
		t.Fatalf("超量事件应被丢弃，却收到 %+v (second=%d)", got, second.ID)
	default:
	}
}

func TestHubHistoryAndClose(t *testing.T) {
	hub := realtime.NewHub()
	for i := 0; i < 25; i++ {
		hub.Publish("public", "tick", i)
	}
	hub.Publish("admin", "secret", "x")
	hist := hub.History("public")
	// 历史窗口总上限为 20：最后一条是 admin 事件，因此 public 事件占 19 条。
	if len(hist) != 19 {
		t.Fatalf("public 历史应为 19，实际 %d", len(hist))
	}
	if hist[0].Data != 6 || hist[len(hist)-1].Data != 24 {
		t.Fatalf("history 窗口异常: first=%v last=%v", hist[0].Data, hist[len(hist)-1].Data)
	}
	if all := hub.History(""); len(all) != 20 {
		t.Fatalf("全部历史应为 20，实际 %d", len(all))
	}
	if adminHist := hub.History("admin"); len(adminHist) != 1 {
		t.Fatalf("admin 历史 = %d", len(adminHist))
	}

	ch, cancel := hub.Subscribe("public", 1)
	hub.Close()
	if _, ok := <-ch; ok {
		t.Fatal("Close 后订阅通道应关闭")
	}
	cancel() // 关闭后取消不应 panic
	if hub.Count("") != 0 {
		t.Fatalf("Close 后订阅数 = %d", hub.Count(""))
	}
	// 关闭后新订阅立即返回已关闭通道。
	closed, c2 := hub.Subscribe("public", 1)
	if _, ok := <-closed; ok {
		t.Fatal("Close 后新订阅应得到已关闭通道")
	}
	c2()
}

func TestHubSetClock(t *testing.T) {
	hub := realtime.NewHub()
	fixed := time.Unix(1_700_000_000, 0)
	hub.SetClock(func() time.Time { return fixed })
	ev := hub.Publish("public", "x", nil)
	if !ev.Time.Equal(fixed) {
		t.Fatalf("事件时间 = %v, 期望 %v", ev.Time, fixed)
	}
}
