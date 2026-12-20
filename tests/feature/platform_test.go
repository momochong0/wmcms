package feature_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

// TestRememberMeAutoLoginAndLogout 覆盖「记住我」签发、自动登录轮换、旧令牌失效与登出撤销。
func TestRememberMeAutoLoginAndLogout(t *testing.T) {
	env := newTestEnv(t, false)
	ctx := context.Background()
	audit := webman.MustResolve[*services.Audit]()

	c := env.client()
	loginPage := c.get("/admin/login")
	mustStatus(t, loginPage, http.StatusOK)
	rec := c.postForm("/admin/login", url.Values{
		"csrf_token": {csrfFrom(t, loginPage)},
		"email":      {"editor@example.com"},
		"password":   {"editor12345"},
		"remember":   {"on"},
		"next":       {""},
	})
	mustStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/admin" {
		t.Fatalf("登录后跳转 = %q, want /admin", loc)
	}
	oldRemember := c.cookies["wmcms_remember"]
	if oldRemember == "" {
		t.Fatal("勾选记住我后应写入 wmcms_remember Cookie")
	}
	if !strings.Contains(oldRemember, ":") {
		t.Errorf("记住我 Cookie 应为 selector:validator 格式，得到 %q", oldRemember)
	}
	if c.cookies["wmcms_session"] == "" {
		t.Fatal("登录后缺少会话 Cookie")
	}

	// 丢弃会话 Cookie，仅凭记住我 Cookie 访问后台应自动登录并轮换令牌。
	delete(c.cookies, "wmcms_session")
	auto := c.get("/admin")
	mustStatus(t, auto, http.StatusOK)
	mustContain(t, auto, "仪表盘", "编辑")
	newRemember := c.cookies["wmcms_remember"]
	if newRemember == "" || newRemember == oldRemember {
		t.Fatalf("自动登录应轮换记住我 Cookie: old=%q new=%q", oldRemember, newRemember)
	}
	if c.cookies["wmcms_session"] == "" {
		t.Fatal("自动登录后应建立新会话 Cookie")
	}
	logs, err := audit.List(ctx, services.AuditFilter{Action: "auth.remember_login", Page: 1, PerPage: 20})
	if err != nil {
		t.Fatalf("查询审计日志失败: %v", err)
	}
	if logs.Total < 1 || logs.Items[0].Action != "auth.remember_login" || logs.Items[0].UserName != "编辑" {
		t.Errorf("自动登录应写入 auth.remember_login 审计: %+v", logs.Items)
	}

	// 旧令牌为一次性使用：轮换后再次使用旧 Cookie 必须被拒绝并清理。
	replay := env.client()
	replay.cookies["wmcms_remember"] = oldRemember
	stale := replay.get("/admin")
	mustStatus(t, stale, http.StatusFound)
	if loc := stale.Header().Get("Location"); !strings.HasPrefix(loc, "/admin/login") {
		t.Errorf("旧记住我令牌应被重定向到登录页，得到 %q", loc)
	}
	if _, ok := replay.cookies["wmcms_remember"]; ok {
		t.Errorf("失效的记住我 Cookie 应被清除，仍残留 %q", replay.cookies["wmcms_remember"])
	}

	// 登出：撤销当前记住我令牌并清除 Cookie；之后旧/当前令牌均不可再用。
	currentRemember := newRemember
	logout := c.postForm("/admin/logout", url.Values{"csrf_token": {pageCSRF(t, c, "/admin")}})
	mustStatus(t, logout, http.StatusSeeOther)
	if loc := logout.Header().Get("Location"); loc != "/admin/login" {
		t.Errorf("登出后跳转 = %q, want /admin/login", loc)
	}
	if _, ok := c.cookies["wmcms_remember"]; ok {
		t.Error("登出后应清除记住我 Cookie")
	}
	afterLogout := env.client()
	afterLogout.cookies["wmcms_remember"] = currentRemember
	again := afterLogout.get("/admin")
	mustStatus(t, again, http.StatusFound)
	if loc := again.Header().Get("Location"); !strings.HasPrefix(loc, "/admin/login") {
		t.Errorf("登出后旧记住我令牌应失效，得到 %q", loc)
	}
	logoutLogs, err := audit.List(ctx, services.AuditFilter{Action: "auth.logout", Page: 1, PerPage: 10})
	if err != nil {
		t.Fatalf("查询登出审计失败: %v", err)
	}
	if logoutLogs.Total < 1 {
		t.Error("登出应写入 auth.logout 审计日志")
	}
}

// TestSessionsPageAndForceRevoke 覆盖会话列表、当前设备保护、越权限制与管理员强制下线。
func TestSessionsPageAndForceRevoke(t *testing.T) {
	env := newTestEnv(t, false)
	ctx := context.Background()
	sessions := webman.MustResolve[*services.Sessions]()
	audit := webman.MustResolve[*services.Audit]()

	admin := env.login("admin@example.com", "admin12345")
	editor := env.login("editor@example.com", "editor12345")

	adminList, err := sessions.ListActive(ctx, env.adminID)
	if err != nil || len(adminList) != 1 {
		t.Fatalf("管理员活跃会话异常: %+v, %v", adminList, err)
	}
	editorList, err := sessions.ListActive(ctx, env.editorID)
	if err != nil || len(editorList) != 1 {
		t.Fatalf("编辑活跃会话异常: %+v, %v", editorList, err)
	}
	adminSessionID := adminList[0].ID
	editorSessionID := editorList[0].ID

	// 管理员查看全部活跃会话：同时看到管理员与编辑。
	adminPage := admin.get("/admin/sessions")
	mustStatus(t, adminPage, http.StatusOK)
	mustContain(t, adminPage, "登录会话", "当前设备", "admin@example.com", "editor@example.com", "当前共有 2 个活跃登录会话")

	// 编辑仅能看到本人会话（不展示用户列），且当前设备不提供「强制下线」按钮。
	editorPage := editor.get("/admin/sessions")
	mustStatus(t, editorPage, http.StatusOK)
	mustContain(t, editorPage, "登录会话", "当前设备", "当前共有 2 个活跃登录会话")
	mustNotContain(t, editorPage, "admin@example.com", "editor@example.com", fmt.Sprintf("/admin/sessions/%s/revoke", editorSessionID))

	// 编辑不能撤销当前会话。
	edCSRF := csrfFrom(t, editorPage)
	selfRevoke := editor.postForm(fmt.Sprintf("/admin/sessions/%s/revoke", editorSessionID), url.Values{"csrf_token": {edCSRF}})
	mustStatus(t, selfRevoke, http.StatusSeeOther)
	if loc := selfRevoke.Header().Get("Location"); loc != "/admin/sessions" {
		t.Errorf("撤销当前会话后跳转 = %q", loc)
	}
	mustContain(t, editor.get("/admin/sessions"), "不能强制下线当前会话")
	if rec, _ := sessions.Get(ctx, editorSessionID); rec == nil || rec.RevokedAt != nil {
		t.Error("当前会话不应被撤销")
	}

	// 编辑不能撤销其他用户的会话。
	crossRevoke := editor.postForm(fmt.Sprintf("/admin/sessions/%s/revoke", adminSessionID), url.Values{"csrf_token": {edCSRF}})
	mustStatus(t, crossRevoke, http.StatusSeeOther)
	mustContain(t, editor.get("/admin/sessions"), "无权下线其他用户的会话")
	if rec, _ := sessions.Get(ctx, adminSessionID); rec == nil || rec.RevokedAt != nil {
		t.Error("越权撤销不应影响管理员会话")
	}
	mustStatus(t, admin.get("/admin"), http.StatusOK)

	// 不存在的会话给出提示。
	missing := editor.postForm("/admin/sessions/no-such-session/revoke", url.Values{"csrf_token": {edCSRF}})
	mustStatus(t, missing, http.StatusSeeOther)
	mustContain(t, editor.get("/admin/sessions"), "会话不存在或已失效")

	// 管理员强制下线编辑的设备：编辑后续请求被踢回登录页。
	adminCSRF := pageCSRF(t, admin, "/admin/sessions")
	revoke := admin.postForm(fmt.Sprintf("/admin/sessions/%s/revoke", editorSessionID), url.Values{"csrf_token": {adminCSRF}})
	mustStatus(t, revoke, http.StatusSeeOther)
	if loc := revoke.Header().Get("Location"); loc != "/admin/sessions" {
		t.Errorf("强制下线后跳转 = %q", loc)
	}
	follow := admin.get("/admin/sessions")
	mustStatus(t, follow, http.StatusOK)
	mustContain(t, follow, "已强制下线该设备的会话")
	mustNotContain(t, follow, "editor@example.com")

	kicked := editor.get("/admin")
	mustStatus(t, kicked, http.StatusFound)
	if loc := kicked.Header().Get("Location"); !strings.HasPrefix(loc, "/admin/login") {
		t.Errorf("被强制下线后访问后台应跳转登录，得到 %q", loc)
	}
	if active, _ := sessions.ListActive(ctx, env.editorID); len(active) != 0 {
		t.Errorf("编辑活跃会话应为空，得到 %+v", active)
	}
	if n, _ := sessions.CountActive(ctx); n != 1 {
		t.Errorf("活跃会话总数 = %d, want 1", n)
	}
	auditList, err := audit.List(ctx, services.AuditFilter{Action: "session.revoke", Page: 1, PerPage: 10})
	if err != nil {
		t.Fatalf("查询审计日志失败: %v", err)
	}
	if auditList.Total < 1 || !strings.Contains(auditList.Items[0].Description, "强制下线") {
		t.Errorf("强制下线应写入 session.revoke 审计: %+v", auditList.Items)
	}
}

// TestArticleTrashRestoreAndForceDelete 覆盖文章软删除、回收站、恢复与彻底删除。
func TestArticleTrashRestoreAndForceDelete(t *testing.T) {
	env := newTestEnv(t, false)
	ctx := context.Background()
	admin := env.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, admin, "/admin/articles")

	art, err := env.articles.Create(ctx, services.ArticleInput{
		Title:    "回收站测试文章",
		Slug:     "trash-demo",
		Body:     "<p>回收站正文</p>",
		Status:   models.StatusPublished,
		AuthorID: &env.adminID,
	})
	if err != nil {
		t.Fatalf("创建测试文章失败: %v", err)
	}
	mustStatus(t, env.client().get("/article/trash-demo"), http.StatusOK)
	mustStatus(t, env.client().get("/api/v1/articles/trash-demo"), http.StatusOK)

	// 删除：移入回收站，前台与 API 不再可见。
	del := admin.postForm(fmt.Sprintf("/admin/articles/%d/delete", art.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, del, http.StatusSeeOther)
	if loc := del.Header().Get("Location"); loc != "/admin/articles" {
		t.Errorf("删除文章后跳转 = %q", loc)
	}
	listPage := admin.get("/admin/articles")
	mustContain(t, listPage, "文章已删除")
	mustNotContain(t, listPage, "回收站测试文章")
	mustStatus(t, env.client().get("/article/trash-demo"), http.StatusNotFound)
	mustStatus(t, env.client().get("/api/v1/articles/trash-demo"), http.StatusNotFound)
	if _, err := env.articles.GetByID(ctx, art.ID); !errors.Is(err, services.ErrNotFound) {
		t.Errorf("删除后 GetByID 应返回 ErrNotFound，得到 %v", err)
	}
	deleted, err := env.articles.GetByIDWithDeleted(ctx, art.ID)
	if err != nil || deleted.DeletedAt == nil || deleted.DeletedTime().IsZero() {
		t.Errorf("删除后应保留软删除记录与删除时间: %+v, %v", deleted, err)
	}

	trash := admin.get("/admin/articles/trash")
	mustStatus(t, trash, http.StatusOK)
	mustContain(t, trash, "文章回收站", "回收站测试文章", "/article/trash-demo", "彻底删除")
	mustStatus(t, admin.get("/admin/articles?q=回收站"), http.StatusOK)

	// 恢复：重新回到后台列表并可在前台访问。
	restore := admin.postForm(fmt.Sprintf("/admin/articles/%d/restore", art.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, restore, http.StatusSeeOther)
	if loc := restore.Header().Get("Location"); loc != "/admin/articles/trash" {
		t.Errorf("恢复文章后跳转 = %q", loc)
	}
	trashAfter := admin.get("/admin/articles/trash")
	mustContain(t, trashAfter, "已恢复", "回收站是空的")
	restored, err := env.articles.GetByID(ctx, art.ID)
	if err != nil || restored.DeletedAt != nil {
		t.Errorf("恢复后的文章不应带 deleted_at: %+v, %v", restored, err)
	}
	mustStatus(t, env.client().get("/article/trash-demo"), http.StatusOK)
	mustStatus(t, env.client().get("/api/v1/articles/trash-demo"), http.StatusOK)

	// 再次删除后彻底删除：记录与关联标签关系一并清除。
	delAgain := admin.postForm(fmt.Sprintf("/admin/articles/%d/delete", art.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, delAgain, http.StatusSeeOther)
	purge := admin.postForm(fmt.Sprintf("/admin/articles/%d/force-delete", art.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, purge, http.StatusSeeOther)
	if loc := purge.Header().Get("Location"); loc != "/admin/articles/trash" {
		t.Errorf("彻底删除后跳转 = %q", loc)
	}
	trashFinal := admin.get("/admin/articles/trash")
	mustContain(t, trashFinal, "文章已彻底删除", "回收站是空的")
	if _, err := env.articles.GetByIDWithDeleted(ctx, art.ID); !errors.Is(err, services.ErrNotFound) {
		t.Errorf("彻底删除后不应再查到文章，得到 %v", err)
	}

	// 未删除或不存在文章的恢复/彻底删除给出错误提示。
	badRestore := admin.postForm("/admin/articles/999999/restore", url.Values{"csrf_token": {csrf}})
	mustStatus(t, badRestore, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/articles/trash"), "文章不存在或未被删除")
	badPurge := admin.postForm(fmt.Sprintf("/admin/articles/%d/force-delete", art.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, badPurge, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/articles/trash"), "文章不存在或未被删除")

	audit := webman.MustResolve[*services.Audit]()
	for _, action := range []string{"article.delete", "article.restore", "article.force_delete"} {
		logs, err := audit.List(ctx, services.AuditFilter{Action: action, Page: 1, PerPage: 10})
		if err != nil {
			t.Fatalf("查询审计 %s 失败: %v", action, err)
		}
		if logs.Total < 1 {
			t.Errorf("应记录审计动作 %s", action)
		}
	}
}

// TestAuditPageAndFilters 覆盖审计日志页面的管理员权限与筛选。
func TestAuditPageAndFilters(t *testing.T) {
	env := newTestEnv(t, false)
	admin := env.login("admin@example.com", "admin12345")
	editor := env.login("editor@example.com", "editor12345")

	csrf := pageCSRF(t, admin, "/admin/articles/create")
	created := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"审计用文章"}, "slug": {"audit-article"}, "excerpt": {""},
		"body": {"<p>正文</p>"}, "status": {"draft"}, "category_id": {""}, "published_at": {""},
		"tags": {""}, "cover_image": {""},
	})
	mustStatus(t, created, http.StatusSeeOther)

	all := admin.get("/admin/audit")
	mustStatus(t, all, http.StatusOK)
	mustContain(t, all, "操作审计", "登录成功", "创建文章", "审计用文章", "登录后台（admin@example.com）", "登录后台（editor@example.com）")

	// 按动作精确筛选：只出现 article.create。
	byAction := admin.get("/admin/audit?action=article.create")
	mustStatus(t, byAction, http.StatusOK)
	mustContain(t, byAction, "创建文章", "审计用文章")
	mustNotContain(t, byAction, "登录后台")

	// 关键词筛选：匹配操作人/动作/描述。
	byQuery := admin.get("/admin/audit?q=" + url.QueryEscape("editor@example.com"))
	mustStatus(t, byQuery, http.StatusOK)
	mustContain(t, byQuery, "登录后台（editor@example.com）")
	mustNotContain(t, byQuery, "登录后台（admin@example.com）", "审计用文章")

	empty := admin.get("/admin/audit?q=no-such-audit-keyword")
	mustStatus(t, empty, http.StatusOK)
	mustContain(t, empty, "暂无符合条件的审计日志")

	// 编辑无权限查看审计页，也不显示导航入口。
	denied := editor.get("/admin/audit")
	mustStatus(t, denied, http.StatusForbidden)
	mustNotContain(t, editor.get("/admin"), `href="/admin/audit"`)
	// 未登录访问重定向到登录页。
	guest := env.client().get("/admin/audit")
	mustStatus(t, guest, http.StatusFound)
	if loc := guest.Header().Get("Location"); !strings.HasPrefix(loc, "/admin/login") {
		t.Errorf("未登录访问审计页应跳转登录，得到 %q", loc)
	}
}

// TestNotificationsCenterAndAuthorization 覆盖站内通知列表、已读、全部已读、删除与越权保护。
func TestNotificationsCenterAndAuthorization(t *testing.T) {
	env := newTestEnv(t, false)
	ctx := context.Background()
	notifications := webman.MustResolve[*services.Notifications]()

	n1, err := notifications.Notify(ctx, env.adminID, "info", "文章已发布", "文章「示例」已发布", "/article/demo")
	if err != nil {
		t.Fatalf("发送通知失败: %v", err)
	}
	n2, err := notifications.Notify(ctx, env.adminID, "warning", "待处理事项", "请检查站点设置", "")
	if err != nil {
		t.Fatalf("发送通知失败: %v", err)
	}
	editorNotif, err := notifications.Notify(ctx, env.editorID, "success", "编辑专属通知", "仅编辑可见", "/admin/profile")
	if err != nil {
		t.Fatalf("发送通知失败: %v", err)
	}

	admin := env.login("admin@example.com", "admin12345")

	// 仪表盘显示未读角标与最近通知（仅当前用户）。
	dash := admin.get("/admin")
	mustStatus(t, dash, http.StatusOK)
	mustContain(t, dash, "站内通知", "nav-badge", "待处理事项", "文章已发布")
	mustNotContain(t, dash, "编辑专属通知")

	page := admin.get("/admin/notifications")
	mustStatus(t, page, http.StatusOK)
	mustContain(t, page, "全部通知", "文章已发布", "待处理事项", "未读 <span>2</span>", "/article/demo")
	mustNotContain(t, page, "编辑专属通知")
	csrf := csrfFrom(t, page)

	// 筛选未读。
	unreadOnly := admin.get("/admin/notifications?filter=unread")
	mustStatus(t, unreadOnly, http.StatusOK)
	mustContain(t, unreadOnly, "文章已发布", "待处理事项")

	// 标为已读单个通知。
	read := admin.postForm(fmt.Sprintf("/admin/notifications/%d/read", n1.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, read, http.StatusSeeOther)
	if loc := read.Header().Get("Location"); loc != "/admin/notifications" {
		t.Errorf("标记已读后跳转 = %q", loc)
	}
	afterRead := admin.get("/admin/notifications")
	mustContain(t, afterRead, "通知已标为已读", "未读 <span>1</span>")
	unreadPage := admin.get("/admin/notifications?filter=unread")
	mustContain(t, unreadPage, "待处理事项")
	mustNotContain(t, unreadPage, "文章已发布")
	if n, _ := notifications.UnreadCount(ctx, env.adminID); n != 1 {
		t.Errorf("管理员未读数 = %d, want 1", n)
	}

	// 越权：编辑的通知对管理员不可见，既不能标已读也不能删除。
	crossRead := admin.postForm(fmt.Sprintf("/admin/notifications/%d/read", editorNotif.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, crossRead, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/notifications"), "通知不存在或已被删除")
	crossDelete := admin.postForm(fmt.Sprintf("/admin/notifications/%d/delete", editorNotif.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, crossDelete, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/notifications"), "通知不存在或已被删除")
	if n, _ := notifications.UnreadCount(ctx, env.editorID); n != 1 {
		t.Errorf("编辑的未读通知不应被管理员改动，未读数 = %d", n)
	}
	if list, _ := notifications.ListForUser(ctx, env.editorID, false, 10); len(list) != 1 || list[0].Title != "编辑专属通知" {
		t.Errorf("编辑通知记录不应被删除: %+v", list)
	}

	// 全部标为已读。
	readAll := admin.postForm("/admin/notifications/read-all", url.Values{"csrf_token": {csrf}})
	mustStatus(t, readAll, http.StatusSeeOther)
	afterAll := admin.get("/admin/notifications")
	mustContain(t, afterAll, "已将 1 条通知标为已读", "未读 <span>0</span>")
	mustNotContain(t, afterAll, `action="/admin/notifications/read-all"`)
	if n, _ := notifications.UnreadCount(ctx, env.adminID); n != 0 {
		t.Errorf("全部已读后未读数 = %d, want 0", n)
	}

	// 删除本人通知。
	del := admin.postForm(fmt.Sprintf("/admin/notifications/%d/delete", n2.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, del, http.StatusSeeOther)
	afterDel := admin.get("/admin/notifications")
	mustContain(t, afterDel, "通知已删除", "文章已发布")
	mustNotContain(t, afterDel, "待处理事项")
	if list, _ := notifications.ListForUser(ctx, env.adminID, false, 10); len(list) != 1 || list[0].ID != n1.ID {
		t.Errorf("删除后管理员通知列表异常: %+v", list)
	}

	// 删除不存在的通知给出提示。
	missing := admin.postForm("/admin/notifications/999999/delete", url.Values{"csrf_token": {csrf}})
	mustStatus(t, missing, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/notifications"), "通知不存在或已被删除")
}
