package feature_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/bootstrap"
	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
	"github.com/momochong0/wmcms/database/seeders"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/schedule"
	"github.com/momochong0/wmcms/services"
)

// testEnv 是每个 feature 测试独立的应用环境：临时数据库、会话、日志与上传目录。
// 注意：webman.BuildApp 会替换进程级全局配置/容器/日志，因此 feature 测试不能并行。
type testEnv struct {
	t          *testing.T
	app        *webman.App
	db         *sql.DB
	root       string
	dbPath     string
	uploadsDir string
	auth       *services.Auth
	articles   *services.Articles
	categories *services.Categories
	tags       *services.Tags
	pages      *services.Pages
	settings   *services.Settings
	media      *services.Media
	queue      *services.Queue
	kernel     *schedule.Kernel
	adminID    int64
	editorID   int64
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "config", "app.yaml")); err != nil {
		t.Fatalf("未找到仓库根目录（缺少 config/app.yaml）: %s", root)
	}
	return root
}

// newTestEnv 构建隔离测试应用。demo 为 true 时写入示例内容。
func newTestEnv(t *testing.T, demo bool) *testEnv {
	t.Helper()
	root := repoRoot(t)
	tmp := t.TempDir()
	env := &testEnv{
		t:          t,
		root:       root,
		dbPath:     filepath.Join(tmp, "database.sqlite"),
		uploadsDir: filepath.Join(tmp, "uploads"),
	}
	t.Setenv("APP_DEBUG", "false")
	t.Setenv("BACKUP_DIR", filepath.Join(tmp, "backups"))
	t.Setenv("DATABASE_PATH", env.dbPath)
	t.Setenv("RUNTIME_PATH", filepath.Join(tmp, "runtime"))
	t.Setenv("LOG_DIR", filepath.Join(tmp, "runtime", "logs"))
	t.Setenv("SESSION_PATH", filepath.Join(tmp, "runtime", "session"))
	t.Setenv("UPLOADS_DIR", env.uploadsDir)
	t.Setenv("SESSION_SECRET", "wmcms-feature-test-session-secret")
	t.Setenv("WMCMS_BASE_PATH", "")
	t.Setenv("WEBMANGO_ROLE", "")

	app, _, err := webman.BuildApp(bootstrap.OptionsAt(root))
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	db := webman.MustResolve[*sql.DB]()
	t.Cleanup(func() {
		_ = db.Close()
		_ = app.Logger().Close()
	})
	env.app = app
	env.db = db
	env.auth = webman.MustResolve[*services.Auth]()
	env.articles = webman.MustResolve[*services.Articles]()
	env.categories = webman.MustResolve[*services.Categories]()
	env.tags = webman.MustResolve[*services.Tags]()
	env.pages = webman.MustResolve[*services.Pages]()
	env.settings = webman.MustResolve[*services.Settings]()
	env.media = webman.MustResolve[*services.Media]()
	env.queue = webman.MustResolve[*services.Queue]()
	env.kernel = webman.MustResolve[*schedule.Kernel]()

	ctx := context.Background()
	if _, err := database.Migrate(ctx, db, migrations.All()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	admin, err := env.auth.CreateUser(ctx, "管理员", "admin@example.com", "admin12345", models.RoleAdmin)
	if err != nil {
		t.Fatalf("创建管理员失败: %v", err)
	}
	editor, err := env.auth.CreateUser(ctx, "编辑", "editor@example.com", "editor12345", models.RoleEditor)
	if err != nil {
		t.Fatalf("创建编辑失败: %v", err)
	}
	env.adminID = admin.ID
	env.editorID = editor.ID

	if demo {
		if _, err := seeders.Demo(ctx, db); err != nil {
			t.Fatalf("写入示例数据失败: %v", err)
		}
	}
	return env
}

// ---------- 测试 HTTP 客户端（手工维护 Cookie，不发起真实网络请求） ----------

type testClient struct {
	env     *testEnv
	cookies map[string]string
}

func (e *testEnv) client() *testClient {
	return &testClient{env: e, cookies: map[string]string{}}
}

func (c *testClient) clone() *testClient {
	cp := &testClient{env: c.env, cookies: map[string]string{}}
	for k, v := range c.cookies {
		cp.cookies[k] = v
	}
	return cp
}

func (c *testClient) cookieHeader() string {
	parts := make([]string, 0, len(c.cookies))
	for k, v := range c.cookies {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

func (c *testClient) do(req *http.Request) *httptest.ResponseRecorder {
	if len(c.cookies) > 0 {
		req.Header.Set("Cookie", c.cookieHeader())
	}
	if req.Host == "" {
		req.Host = "example.com"
	}
	rec := httptest.NewRecorder()
	c.env.app.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.MaxAge < 0 || ck.Value == "" {
			delete(c.cookies, ck.Name)
			continue
		}
		c.cookies[ck.Name] = ck.Value
	}
	return rec
}

func (c *testClient) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	return c.do(req)
}

func (c *testClient) getAccept(path, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept", accept)
	return c.do(req)
}

func (c *testClient) postForm(path string, values url.Values) *httptest.ResponseRecorder {
	body := strings.NewReader(values.Encode())
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

type uploadFile struct {
	field    string
	filename string
	content  []byte
}

func (c *testClient) postMultipart(path string, fields url.Values, files ...uploadFile) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, vals := range fields {
		for _, v := range vals {
			_ = mw.WriteField(k, v)
		}
	}
	for _, f := range files {
		fw, err := mw.CreateFormFile(f.field, f.filename)
		if err != nil {
			c.env.t.Fatalf("构造 multipart 失败: %v", err)
		}
		if _, err := fw.Write(f.content); err != nil {
			c.env.t.Fatalf("写入 multipart 失败: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		c.env.t.Fatalf("关闭 multipart 失败: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return c.do(req)
}

var csrfPattern = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

// csrfFrom 从已渲染的页面 HTML 中提取 csrf_token 隐藏字段。
func csrfFrom(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	m := csrfPattern.FindStringSubmatch(rec.Body.String())
	if len(m) != 2 {
		t.Fatalf("页面中未找到 csrf_token 字段（status=%d, path）:\n%s", rec.Code, truncateBody(rec.Body.String()))
	}
	return m[1]
}

// login 以指定账号登录后台并返回已带会话 Cookie 的客户端；失败会终止测试。
func (e *testEnv) login(email, password string) *testClient {
	e.t.Helper()
	c := e.client()
	loginPage := c.get("/admin/login")
	mustStatus(e.t, loginPage, http.StatusOK)
	csrf := csrfFrom(e.t, loginPage)
	rec := c.postForm("/admin/login", url.Values{
		"csrf_token": {csrf},
		"email":      {email},
		"password":   {password},
		"next":       {""},
	})
	mustStatus(e.t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/admin" {
		e.t.Fatalf("登录后应跳转到 /admin，得到 %q", loc)
	}
	return c
}

// pageCSRF 以已登录客户端打开页面并提取当前会话的 CSRF 令牌。
func pageCSRF(t *testing.T, c *testClient, path string) string {
	t.Helper()
	rec := c.get(path)
	mustStatus(t, rec, http.StatusOK)
	return csrfFrom(t, rec)
}

func mustStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("状态码 = %d, 期望 %d; Location=%q; body=%s", rec.Code, want, rec.Header().Get("Location"), truncateBody(rec.Body.String()))
	}
}

func truncateBody(s string) string {
	r := []rune(s)
	if len(r) > 600 {
		return string(r[:600]) + "…"
	}
	return s
}

func mustContain(t *testing.T, rec *httptest.ResponseRecorder, wants ...string) {
	t.Helper()
	body := rec.Body.String()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Fatalf("响应中缺少 %q:\n%s", want, truncateBody(body))
		}
	}
}

func mustNotContain(t *testing.T, rec *httptest.ResponseRecorder, notWants ...string) {
	t.Helper()
	body := rec.Body.String()
	for _, bad := range notWants {
		if strings.Contains(body, bad) {
			t.Fatalf("响应中不应出现 %q:\n%s", bad, truncateBody(body))
		}
	}
}

// decodeJSON 解析响应体为通用 map。
func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("JSON 解析失败: %v; body=%s", err, truncateBody(rec.Body.String()))
	}
	return out
}

func readAll(t *testing.T, r io.Reader) []byte {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("读取响应体失败: %v", err)
	}
	return b
}
