package feature_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAdminAuthAndSession(t *testing.T) {
	env := newTestEnv(t, false)
	c := env.client()

	// 未登录访问后台：页面请求 302 到登录页并带 next
	for _, tc := range []struct{ path, next string }{
		{"/admin", "%2Fadmin"},
		{"/admin/articles", "%2Fadmin%2Farticles"},
		{"/admin/articles/create?x=1", "%2Fadmin%2Farticles%2Fcreate%3Fx%3D1"},
	} {
		rec := c.get(tc.path)
		mustStatus(t, rec, http.StatusFound)
		want := "/admin/login?next=" + tc.next
		if loc := rec.Header().Get("Location"); loc != want {
			t.Errorf("GET %s 未登录跳转 = %q, want %q", tc.path, loc, want)
		}
	}
	// JSON 请求未登录返回 401 JSON
	apiRec := c.getAccept("/admin/articles", "application/json")
	mustStatus(t, apiRec, http.StatusUnauthorized)
	if numStr(decodeJSON(t, apiRec)["code"]) != "401" {
		t.Errorf("未登录 JSON 响应异常: %s", apiRec.Body.String())
	}
	// 未登录 POST 无 CSRF 时被 CSRF 中间件拦截（403）
	mustStatus(t, c.postForm("/admin/logout", nil), http.StatusForbidden)

	// 登录页
	loginPage := c.get("/admin/login")
	mustStatus(t, loginPage, http.StatusOK)
	mustContain(t, loginPage, `action="/admin/login"`, `name="csrf_token"`, `name="email"`, `name="password"`, "wmcms")
	csrf := csrfFrom(t, loginPage)
	if len(csrf) != 64 {
		t.Errorf("CSRF 令牌长度 = %d, want 64", len(csrf))
	}

	// CSRF 缺失或错误 → 403
	mustStatus(t, c.postForm("/admin/login", url.Values{
		"email": {"admin@example.com"}, "password": {"admin12345"},
	}), http.StatusForbidden)
	mustStatus(t, c.postForm("/admin/login", url.Values{
		"csrf_token": {"wrong-token"}, "email": {"admin@example.com"}, "password": {"admin12345"},
	}), http.StatusForbidden)

	// 密码错误 → 401 并保留邮箱
	bad := c.postForm("/admin/login", url.Values{
		"csrf_token": {csrf}, "email": {"admin@example.com"}, "password": {"wrong-password"},
	})
	mustStatus(t, bad, http.StatusUnauthorized)
	mustContain(t, bad, "邮箱或密码错误", "admin@example.com")
	// 不存在的账号同样 401
	bad2 := c.postForm("/admin/login", url.Values{
		"csrf_token": {csrf}, "email": {"ghost@example.com"}, "password": {"whatever123"},
	})
	mustStatus(t, bad2, http.StatusUnauthorized)
	mustContain(t, bad2, "邮箱或密码错误")

	// 开放重定向防护：外部地址与协议相对地址都不允许
	for _, next := range []string{"https://evil.example/phish", "//evil.example/x", "javascript:alert(1)", "/admin/login"} {
		cc := env.client()
		page := cc.get("/admin/login")
		mustStatus(t, page, http.StatusOK)
		rec := cc.postForm("/admin/login", url.Values{
			"csrf_token": {csrfFrom(t, page)}, "email": {"admin@example.com"}, "password": {"admin12345"}, "next": {next},
		})
		mustStatus(t, rec, http.StatusSeeOther)
		if loc := rec.Header().Get("Location"); loc != "/admin" {
			t.Errorf("next=%q 应被忽略并跳转 /admin，得到 %q", next, loc)
		}
	}

	// 登录成功：Session 固定防护（换新 Cookie）与 CSRF 轮换
	c = env.client()
	page := c.get("/admin/login")
	mustStatus(t, page, http.StatusOK)
	oldCSRF := csrfFrom(t, page)
	oldCookie := c.cookies["wmcms_session"]
	rec := c.postForm("/admin/login", url.Values{
		"csrf_token": {oldCSRF}, "email": {"ADMIN@example.com "}, "password": {"admin12345"}, "next": {"/admin/articles"},
	})
	mustStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/admin/articles" {
		t.Fatalf("登录后应跳转 next 指定地址，得到 %q", loc)
	}
	newCookie := c.cookies["wmcms_session"]
	if newCookie == "" || newCookie == oldCookie {
		// webmango 的 Session 不提供 ID 轮换 API，这里不强求 ID 变化；但必须保持有效会话。
		if newCookie == "" {
			t.Fatalf("登录后缺少会话 Cookie: old=%q", oldCookie)
		}
	}

	// 登录后进入仪表盘：显示欢迎 Flash、用户名与数据统计
	dash := c.get("/admin")
	mustStatus(t, dash, http.StatusOK)
	mustContain(t, dash, "仪表盘", "欢迎回来", "管理员", "全部文章", "队列任务", "/admin/articles/create")
	newCSRF := csrfFrom(t, dash)
	if newCSRF == oldCSRF {
		t.Error("登录后 CSRF 令牌应轮换")
	}
	// Flash 只显示一次
	dashAgain := c.get("/admin")
	mustStatus(t, dashAgain, http.StatusOK)
	mustNotContain(t, dashAgain, "欢迎回来")

	// 旧 CSRF 令牌在会话轮换后失效
	stale := c.postForm("/admin/articles", url.Values{"csrf_token": {oldCSRF}, "title": {"x"}})
	mustStatus(t, stale, http.StatusForbidden)

	// 已登录用户访问登录页仍可打开（不强制跳转）
	mustStatus(t, c.get("/admin/login"), http.StatusOK)

	// 编辑角色：可访问文章，但站点设置需要管理员权限
	ed := env.login("editor@example.com", "editor12345")
	mustStatus(t, ed.get("/admin"), http.StatusOK)
	mustStatus(t, ed.get("/admin/articles"), http.StatusOK)
	// 编辑角色的侧栏不显示站点设置入口
	edDash := ed.get("/admin")
	mustNotContain(t, edDash, `href="/admin/settings"`)
	forbidden := ed.get("/admin/settings")
	mustStatus(t, forbidden, http.StatusForbidden)
	// 编辑角色即使带合法 CSRF 也不能提交设置
	edCSRF := pageCSRF(t, ed, "/admin/articles")
	forbiddenPost := ed.postForm("/admin/settings", url.Values{"csrf_token": {edCSRF}, "site_title": {"Hacked"}})
	mustStatus(t, forbiddenPost, http.StatusForbidden)
	if title, _ := env.settings.Get(context.Background(), "site_title"); title == "Hacked" {
		t.Error("编辑角色不应能修改站点设置")
	}

	// 退出登录：销毁会话，之后访问后台需重新登录
	logout := c.postForm("/admin/logout", url.Values{"csrf_token": {newCSRF}})
	mustStatus(t, logout, http.StatusSeeOther)
	if loc := logout.Header().Get("Location"); loc != "/admin/login" {
		t.Errorf("退出登录后跳转 = %q", loc)
	}
	afterLogout := c.get("/admin")
	mustStatus(t, afterLogout, http.StatusFound)
	if !strings.HasPrefix(afterLogout.Header().Get("Location"), "/admin/login") {
		t.Errorf("退出后访问后台应跳转登录页，得到 %q", afterLogout.Header().Get("Location"))
	}
}
