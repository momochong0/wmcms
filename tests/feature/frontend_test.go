package feature_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var dataPagePattern = regexp.MustCompile(`<div id="(?:app|inertia-root)" data-page="([^"]*)"></div>`)

// inertiaGet 构造携带 Inertia 协议头的 GET 请求。
func inertiaGet(c *testClient, path, version string, extra map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Inertia", "true")
	if version != "" {
		req.Header.Set("X-Inertia-Version", version)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	return c.do(req)
}

// dataPage 从 HTML 中解析 data-page JSON（自动反转义属性）。
func dataPage(t *testing.T, rec *httptest.ResponseRecorder, wantRoot string) map[string]any {
	t.Helper()
	body := rec.Body.String()
	want := `<div id="` + wantRoot + `" data-page="`
	idx := strings.Index(body, want)
	if idx < 0 {
		t.Fatalf("响应缺少 %s:\n%s", want, truncateBody(body))
	}
	rest := body[idx+len(want):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		t.Fatalf("data-page 属性未闭合:\n%s", truncateBody(body))
	}
	raw := html.UnescapeString(rest[:end])
	var page map[string]any
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		t.Fatalf("data-page 不是合法 JSON: %v; raw=%s", err, raw)
	}
	return page
}

func TestInertiaProtocolAndDefaultAssets(t *testing.T) {
	env := newTestEnv(t, true)
	c := env.client()

	// 普通浏览器访问：HTML 保留静态资源回退，并注入首屏 data-page 与 Vary。
	home := c.get("/")
	mustStatus(t, home, http.StatusOK)
	if vary := home.Header().Get("Vary"); !strings.Contains(vary, "X-Inertia") {
		t.Errorf("首页 Vary = %q, 应包含 X-Inertia", vary)
	}
	mustContain(t, home, `<link rel="stylesheet" href="/static/site.css">`, `<div id="app" data-page="`)
	page := dataPage(t, home, "app")
	if page["component"] != "public/list" || page["url"] != "/" || page["version"] != "dev" {
		t.Errorf("首页 data-page 字段异常: %#v", page)
	}
	props, _ := page["props"].(map[string]any)
	if props["Styles"] == nil || props["Site"] == nil {
		t.Errorf("首页 props 缺少共享数据: %#v", props)
	}

	// Inertia JSON 响应：版本一致返回 200 JSON 页面对象与 X-Inertia: true。
	jsonRec := inertiaGet(c, "/", "dev", nil)
	mustStatus(t, jsonRec, http.StatusOK)
	if ct := jsonRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Inertia 响应 Content-Type = %q", ct)
	}
	if jsonRec.Header().Get("X-Inertia") != "true" {
		t.Errorf("Inertia 响应缺少 X-Inertia: true")
	}
	if vary := jsonRec.Header().Get("Vary"); !strings.Contains(vary, "X-Inertia") {
		t.Errorf("Inertia 响应 Vary = %q", vary)
	}
	body := decodeJSON(t, jsonRec)
	if body["component"] != "public/list" || body["url"] != "/" || body["version"] != "dev" {
		t.Errorf("Inertia JSON 页面对象异常: %#v", body)
	}
	if _, ok := body["props"].(map[string]any)["Site"]; !ok {
		t.Errorf("Inertia JSON 缺少共享 props: %#v", body["props"])
	}

	// 部分刷新：PartialData 只返回列出的 props，PartialExcept 排除 props。
	partialRec := inertiaGet(c, "/", "dev", map[string]string{
		"X-Inertia-Partial-Component": "public/list",
		"X-Inertia-Partial-Data":      "PageTitle,Articles",
	})
	mustStatus(t, partialRec, http.StatusOK)
	partialProps := decodeJSON(t, partialRec)["props"].(map[string]any)
	if len(partialProps) != 2 {
		t.Fatalf("PartialData 过滤结果 = %#v", partialProps)
	}
	if _, ok := partialProps["PageTitle"]; !ok {
		t.Errorf("PartialData 缺少 PageTitle: %#v", partialProps)
	}
	if _, ok := partialProps["Articles"]; !ok {
		t.Errorf("PartialData 缺少 Articles: %#v", partialProps)
	}

	exceptRec := inertiaGet(c, "/", "dev", map[string]string{
		"X-Inertia-Partial-Component": "public/list",
		"X-Inertia-Partial-Except":    "Site,Styles",
	})
	mustStatus(t, exceptRec, http.StatusOK)
	exceptProps := decodeJSON(t, exceptRec)["props"].(map[string]any)
	if _, ok := exceptProps["Site"]; ok {
		t.Errorf("PartialExcept 未排除 Site: %#v", exceptProps)
	}
	if _, ok := exceptProps["Styles"]; ok {
		t.Errorf("PartialExcept 未排除 Styles: %#v", exceptProps)
	}
	if _, ok := exceptProps["PageTitle"]; !ok {
		t.Errorf("PartialExcept 不应删除未列出的 PageTitle: %#v", exceptProps)
	}

	// 组件不匹配时不做部分过滤。
	mismatchRec := inertiaGet(c, "/", "dev", map[string]string{
		"X-Inertia-Partial-Component": "admin/dashboard",
		"X-Inertia-Partial-Data":      "PageTitle",
	})
	mustStatus(t, mismatchRec, http.StatusOK)
	mismatchProps := decodeJSON(t, mismatchRec)["props"].(map[string]any)
	if _, ok := mismatchProps["Site"]; !ok {
		t.Errorf("组件不匹配时不应过滤 props: %#v", mismatchProps)
	}

	// 版本冲突：409 + X-Inertia-Location，且不渲染 HTML。
	conflict := inertiaGet(c, "/", "stale-version", nil)
	mustStatus(t, conflict, http.StatusConflict)
	if loc := conflict.Header().Get("X-Inertia-Location"); loc != "/" {
		t.Errorf("版本冲突 X-Inertia-Location = %q", loc)
	}
	if conflict.Body.Len() != 0 {
		t.Errorf("版本冲突响应体应为空，得到 %q", conflict.Body.String())
	}

	// 404 页面同样支持 Inertia JSON。
	notFound := inertiaGet(c, "/article/no-such-article", "dev", nil)
	mustStatus(t, notFound, http.StatusNotFound)
	nfBody := decodeJSON(t, notFound)
	if nfBody["component"] != "public/404" {
		t.Errorf("404 Inertia 组件 = %v", nfBody["component"])
	}
	if nfBody["props"].(map[string]any)["ErrorTitle"] == nil {
		t.Errorf("404 Inertia props 缺少 ErrorTitle: %#v", nfBody["props"])
	}

	// 后台页面：Standalone 登录页与 Admin 页面都按 Inertia 协商并注入 data-page。
	loginPage := c.get("/admin/login")
	mustStatus(t, loginPage, http.StatusOK)
	mustContain(t, loginPage, `<link rel="stylesheet" href="/static/admin.css">`)
	loginObj := dataPage(t, loginPage, "app")
	if loginObj["component"] != "auth/login" {
		t.Errorf("登录页 Inertia 组件 = %v", loginObj["component"])
	}

	admin := env.login("admin@example.com", "admin12345")
	dash := admin.get("/admin")
	mustStatus(t, dash, http.StatusOK)
	mustContain(t, dash, `<link rel="stylesheet" href="/static/admin.css">`, `<script src="/static/admin.js" defer></script>`)
	dashObj := dataPage(t, dash, "app")
	if dashObj["component"] != "admin/dashboard" {
		t.Errorf("后台仪表盘 Inertia 组件 = %v", dashObj["component"])
	}

	adminJSON := inertiaGet(admin, "/admin", "dev", nil)
	mustStatus(t, adminJSON, http.StatusOK)
	adminBody := decodeJSON(t, adminJSON)
	if adminBody["component"] != "admin/dashboard" {
		t.Errorf("后台 Inertia JSON 组件 = %v", adminBody["component"])
	}
	adminProps := adminBody["props"].(map[string]any)
	current, _ := adminProps["CurrentUser"].(map[string]any)
	if current["name"] != "管理员" {
		t.Errorf("后台 props 缺少 CurrentUser: %#v", adminProps)
	}
	// 页面 props 不携带邮箱，保持既有非管理员页面不暴露邮箱的约定。
	if email, _ := current["email"].(string); email != "" {
		t.Errorf("CurrentUser props 不应包含邮箱: %#v", current)
	}
}

func TestFrontendManifestAndInertiaOptions(t *testing.T) {
	tmp := t.TempDir()
	manifestPath := filepath.Join(tmp, "manifest.json")
	manifest := `{
  "resources/public/static/site.css": {"file": "site-abc123.css", "src": "resources/public/static/site.css", "isEntry": true},
  "resources/public/static/admin.css": {"file": "admin-def456.css", "src": "resources/public/static/admin.css", "isEntry": true},
  "resources/public/static/admin.js": {"file": "admin-ghi789.js", "src": "resources/public/static/admin.js", "isEntry": true}
}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FRONTEND_MANIFEST", manifestPath)
	t.Setenv("FRONTEND_BASE_URL", "/static/build")
	t.Setenv("FRONTEND_INERTIA_ROOT", "inertia-root")

	env := newTestEnv(t, true)
	c := env.client()
	home := c.get("/")
	mustStatus(t, home, http.StatusOK)
	mustContain(t, home, `<link rel="stylesheet" href="/static/build/site-abc123.css">`, `<div id="inertia-root" data-page="`)
	mustNotContain(t, home, `/static/site.css"`)
	page := dataPage(t, home, "inertia-root")
	version, _ := page["version"].(string)
	if version == "" || version == "dev" {
		t.Fatalf("加载清单后应使用清单哈希作为 Inertia 版本，得到 %q", version)
	}

	// 使用清单版本请求 Inertia JSON 应通过版本校验。
	jsonRec := inertiaGet(c, "/", version, nil)
	mustStatus(t, jsonRec, http.StatusOK)
	body := decodeJSON(t, jsonRec)
	if body["version"] != version {
		t.Errorf("Inertia 版本 = %v, want %s", body["version"], version)
	}
	// 旧版本触发 409。
	conflict := inertiaGet(c, "/", "old", nil)
	mustStatus(t, conflict, http.StatusConflict)

	// 后台按清单解析 admin.css 与 admin.js。
	login := c.get("/admin/login")
	mustStatus(t, login, http.StatusOK)
	mustContain(t, login, `<link rel="stylesheet" href="/static/build/admin-def456.css">`)
	admin := env.login("admin@example.com", "admin12345")
	dash := admin.get("/admin")
	mustStatus(t, dash, http.StatusOK)
	mustContain(t, dash, `<link rel="stylesheet" href="/static/build/admin-def456.css">`, `<script src="/static/build/admin-ghi789.js" defer></script>`)
}

func TestFrontendInertiaDisabled(t *testing.T) {
	t.Setenv("FRONTEND_INERTIA", "false")
	env := newTestEnv(t, true)
	c := env.client()

	home := c.get("/")
	mustStatus(t, home, http.StatusOK)
	mustContain(t, home, `<link rel="stylesheet" href="/static/site.css">`)
	mustNotContain(t, home, `data-page=`, `X-Inertia`)
	// 关闭 Inertia 后带 X-Inertia 的请求也按普通页面渲染。
	rec := inertiaGet(c, "/", "dev", nil)
	mustStatus(t, rec, http.StatusOK)
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("禁用 Inertia 后 Content-Type = %q", ct)
	}
	if rec.Header().Get("X-Inertia") != "" {
		t.Errorf("禁用 Inertia 后不应返回 X-Inertia 响应头")
	}
}
