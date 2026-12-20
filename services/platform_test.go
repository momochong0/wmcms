package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/momochong0/webmango/go/event"

	"github.com/momochong0/wmcms/events"
	"github.com/momochong0/wmcms/models"
)

func TestSessionsLifecycleIdleTimeoutAndPrune(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	fixed := time.Unix(1_700_000_000, 0)
	s := NewSessions(db, 2*time.Hour)
	s.SetClock(func() time.Time { return fixed })

	auth := NewAuth(db)
	u1, err := auth.CreateUser(ctx, "用户一", "u1@example.com", "password123", models.RoleEditor)
	if err != nil {
		t.Fatalf("CreateUser u1: %v", err)
	}
	u2, _ := auth.CreateUser(ctx, "用户二", "u2@example.com", "password123", models.RoleEditor)

	rec, err := s.Start(ctx, u1.ID, "1.2.3.4", "Mozilla/5.0", false, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(rec.ID) != 48 || rec.UserID != u1.ID || rec.IP != "1.2.3.4" || rec.Remember {
		t.Fatalf("会话记录异常: %+v", rec)
	}
	if _, err := s.Start(ctx, 0, "", "", false, ""); err == nil {
		t.Error("无效 userID 应返回错误")
	}

	// Touch 刷新最后活动时间并返回记录。
	fixed = fixed.Add(30 * time.Minute)
	touched, err := s.Touch(ctx, rec.ID)
	if err != nil {
		t.Fatalf("Touch: %v", err)
	}
	if !touched.LastActivityAt.Equal(fixed) {
		t.Errorf("LastActivityAt = %v, want %v", touched.LastActivityAt, fixed)
	}
	if _, err := s.Touch(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("空会话 ID Touch 应返回 ErrNotFound: %v", err)
	}
	if _, err := s.Touch(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在会话 Touch 应返回 ErrNotFound: %v", err)
	}

	// ListActive / CountActive 仅统计 TTL 内的活跃会话。
	active, err := s.ListActive(ctx, u1.ID)
	if err != nil || len(active) != 1 || active[0].ID != rec.ID {
		t.Fatalf("ListActive 异常: %+v, %v", active, err)
	}
	if n, err := s.CountActive(ctx); err != nil || n != 1 {
		t.Fatalf("CountActive = %d, %v", n, err)
	}

	// 空闲超过 TTL：Touch 返回 ErrNotFound 并标记撤销，不再计入活跃。
	fixed = fixed.Add(3 * time.Hour)
	if _, err := s.Touch(ctx, rec.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("空闲超时应返回 ErrNotFound: %v", err)
	}
	got, err := s.Get(ctx, rec.ID)
	if err != nil || got.RevokedAt == nil {
		t.Fatalf("空闲超时应标记 revoked_at: %+v, %v", got, err)
	}
	if n, _ := s.CountActive(ctx); n != 0 {
		t.Errorf("超时后活跃数 = %d, want 0", n)
	}
	if active, _ := s.ListActive(ctx, u1.ID); len(active) != 0 {
		t.Errorf("超时后 ListActive 应为空: %+v", active)
	}

	// Revoke 幂等；不存在返回 ErrNotFound。
	rec2, err := s.Start(ctx, u1.ID, "", "", true, "deadbeef")
	if err != nil {
		t.Fatalf("Start rec2: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO remember_tokens(user_id, selector, token_hash, expires_at, created_at) VALUES(?,?,?,?,?)`,
		u1.ID, "deadbeef", strings.Repeat("a", 64), fixed.Unix(), fixed.Unix()); err != nil {
		t.Fatalf("插入令牌失败: %v", err)
	}
	if err := s.Revoke(ctx, rec2.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if err := s.Revoke(ctx, rec2.ID); err != nil {
		t.Errorf("重复 Revoke 应幂等: %v", err)
	}
	if err := s.Revoke(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Revoke 不存在会话应返回 ErrNotFound: %v", err)
	}
	// 撤销会话时同步删除关联的记住我令牌。
	var tokenCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM remember_tokens WHERE selector = 'deadbeef'`).Scan(&tokenCount); err != nil {
		t.Fatalf("查询令牌失败: %v", err)
	}
	if tokenCount != 0 {
		t.Errorf("撤销会话后关联记住我令牌应删除，剩余 %d", tokenCount)
	}

	// RevokeByUser 支持保留指定会话。
	r1, _ := s.Start(ctx, u2.ID, "", "", false, "")
	r2, _ := s.Start(ctx, u2.ID, "", "", false, "")
	if n, err := s.RevokeByUser(ctx, u2.ID, r1.ID); err != nil || n != 1 {
		t.Fatalf("RevokeByUser = %d, %v", n, err)
	}
	if got, _ := s.Get(ctx, r1.ID); got == nil || got.RevokedAt != nil {
		t.Errorf("exceptID 指定的会话应保留: %+v", got)
	}
	if got, _ := s.Get(ctx, r2.ID); got == nil || got.RevokedAt == nil {
		t.Errorf("其余会话应被撤销: %+v", got)
	}
	if _, err := s.RevokeByUser(ctx, 0, ""); err == nil {
		t.Error("无效 userID RevokeByUser 应返回错误")
	}

	// ListActiveAll 携带用户信息；PruneBefore 清理旧记录。
	all, err := s.ListActiveAll(ctx, 10)
	if err != nil || len(all) != 1 || all[0].Session.ID != r1.ID {
		t.Fatalf("ListActiveAll 异常: %+v, %v", all, err)
	}
	if n, err := s.PruneBefore(ctx, fixed.Add(time.Hour)); err != nil || n < 3 {
		t.Errorf("PruneBefore = %d, %v", n, err)
	}
}

func TestRememberIssueConsumeRotateAndRevoke(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	fixed := time.Unix(1_700_000_000, 0)
	r := NewRemember(db, 30*24*time.Hour)
	r.SetClock(func() time.Time { return fixed })
	auth := NewAuth(db)
	u7, err := auth.CreateUser(ctx, "用户七", "u7@example.com", "password123", models.RoleEditor)
	if err != nil {
		t.Fatalf("CreateUser u7: %v", err)
	}
	u9, _ := auth.CreateUser(ctx, "用户九", "u9@example.com", "password123", models.RoleEditor)
	u10, _ := auth.CreateUser(ctx, "用户十", "u10@example.com", "password123", models.RoleEditor)
	u11, _ := auth.CreateUser(ctx, "用户十一", "u11@example.com", "password123", models.RoleEditor)

	raw, err := r.Issue(ctx, u7.ID, "10.0.0.1", "UA/1")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	selector, validator, ok := ParseRememberCookie(raw)
	if !ok || len(selector) != 24 || len(validator) != 64 {
		t.Fatalf("令牌格式异常: %q", raw)
	}
	if _, err := r.Issue(ctx, 0, "", ""); err == nil {
		t.Error("无效 userID Issue 应返回错误")
	}
	// 服务端只保存哈希，不保存原始 validator。
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT token_hash FROM remember_tokens WHERE selector = ?`, selector).Scan(&stored); err != nil {
		t.Fatalf("查询令牌失败: %v", err)
	}
	if stored == validator || stored != hashRemember(selector, validator) || len(stored) != 64 {
		t.Errorf("token_hash 异常: %q", stored)
	}

	// Consume 返回用户与新令牌；旧令牌一次性失效。
	uid, newRaw, err := r.Consume(ctx, raw)
	if err != nil || uid != u7.ID || newRaw == raw {
		t.Fatalf("Consume = (%d, %q, %v)", uid, newRaw, err)
	}
	if _, _, err := r.Consume(ctx, raw); !errors.Is(err, ErrRememberInvalid) {
		t.Errorf("旧令牌重放应返回 ErrRememberInvalid: %v", err)
	}
	// 非法格式与不存在的 selector 同样无效。
	for _, bad := range []string{"", "no-colon", ":validator", "selector:", "GHIJKL:validator", strings.Repeat("a", 65) + ":v"} {
		if _, _, err := r.Consume(ctx, bad); !errors.Is(err, ErrRememberInvalid) {
			t.Errorf("非法令牌 %q 应返回 ErrRememberInvalid: %v", bad, err)
		}
	}
	if _, _, err := r.Consume(ctx, strings.Repeat("a", 24)+":"+strings.Repeat("b", 32)); !errors.Is(err, ErrRememberInvalid) {
		t.Errorf("不存在令牌应返回 ErrRememberInvalid: %v", err)
	}

	// 轮换后的新令牌可用。
	uid, rotated, err := r.Consume(ctx, newRaw)
	if err != nil || uid != u7.ID || rotated == newRaw {
		t.Fatalf("新令牌 Consume 异常: %d %q %v", uid, rotated, err)
	}

	// 过期令牌失效。
	fixed = fixed.Add(31 * 24 * time.Hour)
	if _, _, err := r.Consume(ctx, rotated); !errors.Is(err, ErrRememberInvalid) {
		t.Errorf("过期令牌应返回 ErrRememberInvalid: %v", err)
	}

	// Revoke / RevokeByUser / Prune。
	rawA, _ := r.Issue(ctx, u9.ID, "", "")
	rawB, _ := r.Issue(ctx, u9.ID, "", "")
	rawC, _ := r.Issue(ctx, u10.ID, "", "")
	if err := r.Revoke(ctx, rawA); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, _, err := r.Consume(ctx, rawA); !errors.Is(err, ErrRememberInvalid) {
		t.Errorf("已撤销令牌应失效: %v", err)
	}
	if err := r.Revoke(ctx, "invalid"); err != nil {
		t.Errorf("无效格式 Revoke 应忽略: %v", err)
	}
	if n, err := r.RevokeByUser(ctx, u9.ID); err != nil || n != 1 {
		t.Errorf("RevokeByUser = %d, %v, want 1", n, err)
	}
	if _, _, err := r.Consume(ctx, rawB); !errors.Is(err, ErrRememberInvalid) {
		t.Errorf("按用户撤销后令牌应失效: %v", err)
	}
	if _, _, err := r.Consume(ctx, rawC); err != nil {
		t.Errorf("其它用户令牌不应受影响: %v", err)
	}
	rawD, _ := r.Issue(ctx, u11.ID, "", "")
	fixed = fixed.Add(31 * 24 * time.Hour)
	if n, err := r.Prune(ctx); err != nil || n < 1 {
		t.Errorf("Prune = %d, %v", n, err)
	}
	if _, _, err := r.Consume(ctx, rawD); !errors.Is(err, ErrRememberInvalid) {
		t.Errorf("过期令牌应失效: %v", err)
	}
}

func TestAuditRecordListFilterAndPrune(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	fixed := time.Unix(1_700_000_000, 0)
	a := NewAudit(db)
	a.SetClock(func() time.Time { return fixed })

	if _, err := a.Record(ctx, AuditEntry{Action: "  "}); err == nil {
		t.Error("空动作应返回错误")
	}
	uAdmin, err := NewAuth(db).CreateUser(ctx, "管理员", "audit@example.com", "password123", models.RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	uid := uAdmin.ID
	sid := int64(42)
	rec, err := a.Record(ctx, AuditEntry{
		UserID: &uid, UserName: "管理员", Action: "article.create",
		Description: "创建文章", SubjectType: "article", SubjectID: &sid,
		IP: "127.0.0.1", UserAgent: "UA",
	})
	if err != nil || rec.ID == 0 || !rec.CreatedAt.Equal(fixed) {
		t.Fatalf("Record: %+v, %v", rec, err)
	}
	fixed = fixed.Add(time.Minute)
	_, _ = a.Record(ctx, AuditEntry{UserName: "system", Action: "auth.login_failed", Description: "登录失败：100% 无效"})
	fixed = fixed.Add(time.Minute)
	_, _ = a.Record(ctx, AuditEntry{UserID: &uid, UserName: "管理员", Action: "article.delete", Description: "移入回收站"})

	all, err := a.List(ctx, AuditFilter{Page: 1, PerPage: 2})
	if err != nil || all.Total != 3 || len(all.Items) != 2 || all.Items[0].Action != "article.delete" {
		t.Fatalf("List 分页异常: %+v, %v", all, err)
	}
	page2, err := a.List(ctx, AuditFilter{Page: 2, PerPage: 2})
	if err != nil || len(page2.Items) != 1 {
		t.Fatalf("List 第二页异常: %+v, %v", page2, err)
	}
	byAction, err := a.List(ctx, AuditFilter{Action: "article.create"})
	if err != nil || byAction.Total != 1 || byAction.Items[0].SubjectID == nil || *byAction.Items[0].SubjectID != 42 {
		t.Fatalf("按动作筛选异常: %+v, %v", byAction, err)
	}
	byUser, err := a.List(ctx, AuditFilter{UserID: uAdmin.ID})
	if err != nil || byUser.Total != 2 {
		t.Errorf("按用户筛选 total = %d, want 2 (%v)", byUser.Total, err)
	}
	byQuery, err := a.List(ctx, AuditFilter{Query: "100%"})
	if err != nil || byQuery.Total != 1 || !strings.Contains(byQuery.Items[0].Description, "100%") {
		t.Errorf("关键词筛选异常: %+v, %v", byQuery, err)
	}
	if n, err := a.Count(ctx); err != nil || n != 3 {
		t.Errorf("Count = %d, %v", n, err)
	}
	recent, err := a.Recent(ctx, 2)
	if err != nil || len(recent) != 2 || recent[0].Action != "article.delete" {
		t.Errorf("Recent 异常: %+v, %v", recent, err)
	}
	if n, err := a.PruneBefore(ctx, fixed); err != nil || n != 2 {
		t.Errorf("PruneBefore = %d, %v, want 2", n, err)
	}
	if rec.ActionLabel() != "创建文章" {
		t.Errorf("ActionLabel = %q", rec.ActionLabel())
	}
}

func TestNotificationsFlowAndEvents(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	auth := NewAuth(db)
	admin, err := auth.CreateUser(ctx, "管理员", "admin@example.com", "admin12345", models.RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	admin2, _ := auth.CreateUser(ctx, "副管理员", "admin2@example.com", "admin12345", models.RoleAdmin)
	editor, _ := auth.CreateUser(ctx, "编辑", "editor@example.com", "editor12345", models.RoleEditor)
	if _, err := db.ExecContext(ctx, `UPDATE users SET active = 0 WHERE id = ?`, admin2.ID); err != nil {
		t.Fatalf("禁用用户失败: %v", err)
	}

	dispatcher := event.New()
	n := NewNotifications(db, dispatcher)
	fixed := time.Unix(1_700_000_000, 0)
	n.SetClock(func() time.Time { return fixed })

	var emitted []int64
	dispatcher.On(events.NotificationCreated, func(payload any) {
		if ev, ok := payload.(events.NotificationEvent); ok && ev.Notification != nil {
			emitted = append(emitted, ev.Notification.ID)
		}
	})

	if _, err := n.Notify(ctx, 0, "info", "  ", "", ""); err == nil {
		t.Error("无效用户与空标题应返回校验错误")
	}
	first, err := n.Notify(ctx, editor.ID, "weird", "新评论待审核", "有新的评论", "https://evil.example/x")
	if err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if first.Type != "info" || first.URL != "" || first.ReadAt != nil || len(emitted) != 1 {
		t.Fatalf("通知记录或事件异常: %+v, emitted=%v", first, emitted)
	}
	fixed = fixed.Add(time.Minute)
	second, err := n.Notify(ctx, editor.ID, "success", "文章已发布", "", "/admin/articles")
	if err != nil || second.Type != "success" || second.URL != "/admin/articles" {
		t.Fatalf("Notify second: %+v, %v", second, err)
	}

	// NotifyAdmins 只发给启用状态的管理员。
	sent, err := n.NotifyAdmins(ctx, "warning", "系统提醒", "测试", "/admin/settings")
	if err != nil || sent != 1 {
		t.Fatalf("NotifyAdmins = %d, %v, want 1", sent, err)
	}
	if total := len(emitted); total != 3 {
		t.Errorf("notification.created 事件数 = %d, want 3", total)
	}
	adminList, err := n.ListForUser(ctx, admin.ID, false, 10)
	if err != nil || len(adminList) != 1 || adminList[0].Title != "系统提醒" {
		t.Errorf("管理员通知列表异常: %+v, %v", adminList, err)
	}
	if admin2List, _ := n.ListForUser(ctx, admin2.ID, false, 10); len(admin2List) != 0 {
		t.Errorf("禁用管理员不应收到通知: %+v", admin2List)
	}

	// 未读统计 / 仅未读分页。
	if c, err := n.UnreadCount(ctx, editor.ID); err != nil || c != 2 {
		t.Fatalf("UnreadCount = %d, %v", c, err)
	}
	page, err := n.Paginate(ctx, editor.ID, true, 1, 1)
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != second.ID {
		t.Fatalf("Paginate 未读异常: %+v, %v", page, err)
	}
	if unread, _ := n.ListForUser(ctx, editor.ID, true, 10); len(unread) != 2 {
		t.Errorf("未读列表长度 = %d", len(unread))
	}

	// 只能操作本人通知。
	if err := n.MarkRead(ctx, admin.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("越权标已读应返回 ErrNotFound: %v", err)
	}
	if err := n.MarkRead(ctx, editor.ID, first.ID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	if err := n.MarkRead(ctx, editor.ID, first.ID); err != nil {
		t.Errorf("重复 MarkRead 应幂等: %v", err)
	}
	if c, _ := n.UnreadCount(ctx, editor.ID); c != 1 {
		t.Errorf("标记一条后未读数 = %d, want 1", c)
	}
	if err := n.Delete(ctx, admin.ID, second.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("越权删除应返回 ErrNotFound: %v", err)
	}
	if err := n.Delete(ctx, editor.ID, second.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := n.Delete(ctx, editor.ID, second.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("重复删除应返回 ErrNotFound: %v", err)
	}
	_, _ = n.Notify(ctx, editor.ID, "info", "再发一条", "", "")
	if marked, err := n.MarkAllRead(ctx, editor.ID); err != nil || marked != 1 {
		t.Fatalf("MarkAllRead = %d, %v, want 1", marked, err)
	}
	if c, _ := n.UnreadCount(ctx, editor.ID); c != 0 {
		t.Errorf("全部已读后未读数 = %d", c)
	}
	if got := (models.Notification{Type: "warning"}); got.TypeLabel() != "提醒" || !(models.Notification{}).Unread() {
		t.Error("Notification 辅助方法异常")
	}
	if _, err := n.PruneBefore(ctx, fixed.Add(time.Hour)); err != nil {
		t.Errorf("PruneBefore: %v", err)
	}
}

func TestQueueFailedManagementAndBackoffCap(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	now := time.Unix(1_700_000_000, 0)
	q := NewQueue(db, nil, QueueConfig{Name: "default", MaxAttempts: 6, RetryDelay: 10 * time.Second, MaxBackoff: 35 * time.Second})
	q.SetClock(func() time.Time { return now })

	// 指数退避：10s, 20s，之后按 35s 封顶。
	for i, want := range []time.Duration{10 * time.Second, 20 * time.Second, 35 * time.Second, 35 * time.Second, 35 * time.Second} {
		if got := q.backoff(i + 1); got != want {
			t.Errorf("backoff(%d) = %v, want %v", i+1, got, want)
		}
	}
	// 上限小于基数时直接封顶。
	qShort := NewQueue(db, nil, QueueConfig{RetryDelay: 10 * time.Second, MaxBackoff: 5 * time.Second})
	if got := qShort.backoff(1); got != 5*time.Second {
		t.Errorf("上限小于基数时 backoff = %v, want 5s", got)
	}

	// 通过实际失败流程验证封顶与失败清单管理。
	failCount := 0
	q.Register("demo.fail", func(context.Context, json.RawMessage) error {
		failCount++
		return errors.New("boom")
	})
	firstID, err := q.Dispatch(ctx, "demo.fail", nil)
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	// 第 1 次失败后等待 10s；第 2 次后 20s；第 3 次起 35s 封顶。
	expectWait := func(attempt int, want time.Duration) {
		t.Helper()
		res, err := q.WorkOnce(ctx)
		if err != nil || !res.Processed || res.JobID != firstID {
			t.Fatalf("第 %d 次失败执行异常: %+v, %v", attempt, res, err)
		}
		if res.Failed {
			t.Fatalf("第 %d 次不应最终失败: %+v", attempt, res)
		}
		var avail int64
		if err := db.QueryRowContext(ctx, `SELECT available_at FROM jobs WHERE id = ?`, firstID).Scan(&avail); err != nil {
			t.Fatalf("查询 available_at: %v", err)
		}
		if avail != now.Add(want).Unix() {
			t.Errorf("第 %d 次失败后 available_at = %d, want now+%v", attempt, avail, want)
		}
		// 到期前 1 秒不可领取。
		now = now.Add(want - time.Second)
		if probe, _ := q.WorkOnce(ctx); probe.Processed {
			t.Fatalf("第 %d 次退避未到期却被领取: %+v", attempt, probe)
		}
		now = now.Add(time.Second)
	}
	expectWait(1, 10*time.Second)
	expectWait(2, 20*time.Second)
	expectWait(3, 35*time.Second)
	expectWait(4, 35*time.Second)
	expectWait(5, 35*time.Second)
	// 第 6 次失败达到最大次数，标记最终失败。
	res, err := q.WorkOnce(ctx)
	if err != nil || !res.Processed || !res.Failed || res.JobID != firstID {
		t.Fatalf("第 6 次失败应标记最终失败: %+v, %v", res, err)
	}
	if failCount != 6 {
		t.Errorf("处理器执行次数 = %d, want 6", failCount)
	}

	// 再制造两条失败任务（max_attempts=1）。
	extra := make([]int64, 0, 2)
	for i := 0; i < 2; i++ {
		id, err := q.Dispatch(ctx, "demo.fail", nil)
		if err != nil {
			t.Fatalf("Dispatch extra: %v", err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE jobs SET max_attempts = 1 WHERE id = ?`, id); err != nil {
			t.Fatalf("设置 max_attempts 失败: %v", err)
		}
		extra = append(extra, id)
		if r, err := q.WorkOnce(ctx); err != nil || !r.Processed || !r.Failed || r.JobID != id {
			t.Fatalf("额外失败任务异常: %+v, %v", r, err)
		}
	}
	st, err := q.Stats(ctx)
	if err != nil || st.Failed != 3 || st.Pending != 0 || st.Total != 3 {
		t.Fatalf("Stats 异常: %+v, %v", st, err)
	}
	pg, err := q.Failed(ctx, 1, 2)
	if err != nil || pg.Total != 3 || len(pg.Items) != 2 || pg.Page != 1 {
		t.Fatalf("Failed 第一页异常: %+v, %v", pg, err)
	}
	pg2, err := q.Failed(ctx, 2, 2)
	if err != nil || len(pg2.Items) != 1 {
		t.Fatalf("Failed 第二页异常: %+v, %v", pg2, err)
	}
	if err := q.RetryFailed(ctx, firstID); err != nil {
		t.Fatalf("RetryFailed: %v", err)
	}
	if err := q.RetryFailed(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Errorf("非失败任务 RetryFailed 应返回 ErrNotFound: %v", err)
	}
	if err := q.RetryFailed(ctx, 99999); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在任务 RetryFailed 应返回 ErrNotFound: %v", err)
	}
	if n, err := q.RetryAllFailed(ctx); err != nil || n != 2 {
		t.Fatalf("RetryAllFailed = %d, %v, want 2", n, err)
	}
	// 让两条重新失败以便测试删除。
	if _, err := db.ExecContext(ctx, `UPDATE jobs SET failed_at = ? WHERE id IN (?, ?)`, now.Unix(), extra[0], extra[1]); err != nil {
		t.Fatalf("重置失败状态失败: %v", err)
	}
	if err := q.DeleteFailed(ctx, extra[0]); err != nil {
		t.Fatalf("DeleteFailed: %v", err)
	}
	if err := q.DeleteFailed(ctx, extra[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("重复 DeleteFailed 应返回 ErrNotFound: %v", err)
	}
	// 非失败任务不可删除。
	if err := q.DeleteFailed(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Errorf("非失败任务 DeleteFailed 应返回 ErrNotFound: %v", err)
	}
	if n, err := q.FlushFailed(ctx); err != nil || n != 1 {
		t.Errorf("FlushFailed = %d, %v, want 1", n, err)
	}
}

func TestMediaPruneOrphansAndMissing(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	dir := t.TempDir()
	m := NewMedia(db, dir, 5)

	known := strings.Repeat("a", 32) + ".jpg"
	orphan := strings.Repeat("b", 32) + ".png"
	if err := os.WriteFile(filepath.Join(dir, known), []byte("known"), 0o644); err != nil {
		t.Fatalf("写入已知文件失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, orphan), []byte("orphan"), 0o644); err != nil {
		t.Fatalf("写入孤立文件失败: %v", err)
	}
	// 不符合命名规则的文件不应被清理。
	keep := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatalf("写入非媒体文件失败: %v", err)
	}
	// 媒体表记录：一条有文件，一条缺失文件。
	for _, name := range []string{known, strings.Repeat("c", 32) + ".webp"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO media(filename, original_name, mime, size, created_at) VALUES(?,?,?,?,?)`,
			name, name, "image/jpeg", 5, time.Now().Unix()); err != nil {
			t.Fatalf("插入媒体记录失败: %v", err)
		}
	}

	res, err := m.Prune(ctx, true)
	if err != nil {
		t.Fatalf("Prune dry-run: %v", err)
	}
	if res.OrphanFiles != 1 || res.RemovedFiles != 0 || res.MissingFiles != 1 {
		t.Errorf("dry-run 结果异常: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, orphan)); err != nil {
		t.Errorf("dry-run 不应删除文件: %v", err)
	}

	res, err = m.Prune(ctx, false)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.OrphanFiles != 1 || res.RemovedFiles != 1 || res.MissingFiles != 1 {
		t.Errorf("Prune 结果异常: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, orphan)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("孤立文件应被删除: %v", err)
	}
	for _, name := range []string{known, "notes.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("文件 %s 不应被删除: %v", name, err)
		}
	}
	// 目录不存在时返回空结果而非错误。
	empty := NewMedia(db, filepath.Join(dir, "missing-dir"), 5)
	if res, err := empty.Prune(ctx, false); err != nil || res.OrphanFiles != 0 {
		t.Errorf("空目录 Prune 异常: %+v, %v", res, err)
	}
}
