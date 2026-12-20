package feature_test

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestPublicSitePages(t *testing.T) {
	env := newTestEnv(t, true)
	c := env.client()

	// 首页：站点标题、文章卡片、侧栏与安全响应头
	home := c.get("/")
	mustStatus(t, home, http.StatusOK)
	if ct := home.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("首页 Content-Type = %q", ct)
	}
	mustContain(t, home, "<!DOCTYPE html>", "wmcms", "最新文章", "用 webmango 搭建常驻内存内容站", "工程实践")
	mustNotContain(t, home, "草稿：插件化主题系统设计", "下周预告：多语言内容支持")
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "SAMEORIGIN",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	} {
		if got := home.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	// 全部文章：排序与分页
	all := c.get("/articles")
	mustStatus(t, all, http.StatusOK)
	mustContain(t, all, "全部文章", "最新", "最热")
	// 默认每页 6 篇，示例数据有 5 篇已发布（不分页）
	if strings.Contains(all.Body.String(), `class="pagination"`) {
		t.Error("5 篇已发布文章在每页 6 篇时不应出现分页条")
	}
	popular := c.get("/articles?sort=popular")
	mustStatus(t, popular, http.StatusOK)
	mustContain(t, popular, "全部文章")
	oldest := c.get("/articles?sort=oldest")
	mustStatus(t, oldest, http.StatusOK)

	// 越界页码回退到最后一页而不是报错
	page999 := c.get("/articles?page=999")
	mustStatus(t, page999, http.StatusOK)
	mustContain(t, page999, "全部文章")

	// 分类归档
	cat := c.get("/category/engineering")
	mustStatus(t, cat, http.StatusOK)
	mustContain(t, cat, "工程实践", "CMS 数据建模：文章、分类与标签", "SQLite 在中小型内容站中的实践")
	// 侧栏「热门文章」是全局的，这里只检查主列表卡片不包含其他分类的文章
	if strings.Contains(cat.Body.String(), `<h2 class="card-title"><a href="/article/build-content-site-with-webmango">`) {
		t.Error("分类归档页的主列表不应包含其他分类的文章")
	}
	// 不存在的分类返回站点 404 模板
	cat404 := c.get("/category/not-exists")
	mustStatus(t, cat404, http.StatusNotFound)
	mustContain(t, cat404, "404", "返回首页")

	// 标签归档
	tag := c.get("/tag/sqlite")
	mustStatus(t, tag, http.StatusOK)
	mustContain(t, tag, "SQLite 在中小型内容站中的实践", "CMS 数据建模：文章、分类与标签")
	if strings.Contains(tag.Body.String(), `<h2 class="card-title"><a href="/article/build-content-site-with-webmango">`) {
		t.Error("标签归档页的主列表不应包含未使用该标签的文章")
	}
	mustStatus(t, c.get("/tag/not-exists"), http.StatusNotFound)

	// 搜索
	search := c.get("/search?q=SQLite")
	mustStatus(t, search, http.StatusOK)
	mustContain(t, search, "SQLite 在中小型内容站中的实践", "CMS 数据建模：文章、分类与标签")
	searchEmpty := c.get("/search?q=zzzz-no-match")
	mustStatus(t, searchEmpty, http.StatusOK)
	mustContain(t, searchEmpty, "没有找到符合条件的文章")
	// 搜索不应返回草稿
	searchDraft := c.get("/search?q=" + "插件化主题")
	mustStatus(t, searchDraft, http.StatusOK)
	mustNotContain(t, searchDraft, "草稿：插件化主题系统设计")

	// 文章详情
	art := c.get("/article/build-content-site-with-webmango")
	mustStatus(t, art, http.StatusOK)
	mustContain(t, art, "用 webmango 搭建常驻内存内容站", `<div class="prose">`, "返回文章列表")
	if strings.Contains(art.Body.String(), "&lt;p&gt;") {
		t.Error("文章正文应按 HTML 渲染而不是被转义")
	}
	// 阅读数递增
	art2 := c.get("/article/build-content-site-with-webmango")
	mustStatus(t, art2, http.StatusOK)

	// 草稿、定时文章与不存在文章不可访问
	for _, slug := range []string{"draft-theme-system", "next-multilingual-content", "no-such-article"} {
		rec := c.get("/article/" + slug)
		mustStatus(t, rec, http.StatusNotFound)
		mustContain(t, rec, "404", "返回首页")
	}

	// 独立页面：已发布可访问，草稿不可访问
	page := c.get("/page/about")
	mustStatus(t, page, http.StatusOK)
	mustContain(t, page, "关于本站", `<div class="prose">`)
	mustStatus(t, c.get("/page/privacy"), http.StatusNotFound)
	mustStatus(t, c.get("/page/not-exists"), http.StatusNotFound)
	// 主导航包含已发布且标记显示在导航的页面，不包含草稿页
	mustContain(t, home, `/page/about`, `/page/contribute`)
	mustNotContain(t, home, `/page/privacy`)

	// 未知路径使用站点风格 404
	nf := c.get("/definitely-not-here")
	mustStatus(t, nf, http.StatusNotFound)
	mustContain(t, nf, "404", "返回首页")
	if ct := nf.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("站点 404 Content-Type = %q", ct)
	}
}

func TestFeedSitemapRobotsAndStatic(t *testing.T) {
	env := newTestEnv(t, true)
	c := env.client()

	// RSS Feed
	feed := c.get("/feed.xml")
	mustStatus(t, feed, http.StatusOK)
	if ct := feed.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Errorf("feed Content-Type = %q", ct)
	}
	var rss struct {
		XMLName xml.Name `xml:"rss"`
		Channel struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			Items []struct {
				Title string `xml:"title"`
				Link  string `xml:"link"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(feed.Body.Bytes(), &rss); err != nil {
		t.Fatalf("feed 不是合法 XML: %v", err)
	}
	if len(rss.Channel.Items) != 5 {
		t.Errorf("feed 应包含 5 篇已发布文章，得到 %d", len(rss.Channel.Items))
	}
	feedBody := feed.Body.String()
	mustNotContain(t, feed, "draft-theme-system", "next-multilingual-content")
	if !strings.Contains(feedBody, "build-content-site-with-webmango") {
		t.Error("feed 缺少已发布文章链接")
	}

	// Sitemap
	sm := c.get("/sitemap.xml")
	mustStatus(t, sm, http.StatusOK)
	smBody := sm.Body.String()
	if !strings.Contains(smBody, `<urlset`) {
		t.Fatalf("sitemap 格式异常: %s", truncateBody(smBody))
	}
	for _, want := range []string{
		"/category/engineering", "/tag/go", "/page/about", "/article/build-content-site-with-webmango",
		"/article/sqlite-for-small-cms",
	} {
		if !strings.Contains(smBody, want) {
			t.Errorf("sitemap 缺少 %s", want)
		}
	}
	if strings.Contains(smBody, "draft-theme-system") || strings.Contains(smBody, "next-multilingual-content") || strings.Contains(smBody, "/page/privacy") {
		t.Error("sitemap 不应包含草稿或定时内容")
	}

	// Robots
	robots := c.get("/robots.txt")
	mustStatus(t, robots, http.StatusOK)
	if ct := robots.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("robots Content-Type = %q", ct)
	}
	mustContain(t, robots, "Disallow: /admin", "Disallow: /api/", "Sitemap:")

	// 静态资源
	for path, wantType := range map[string]string{
		"/static/site.css":  "text/css",
		"/static/admin.css": "text/css",
		"/static/admin.js":  "javascript",
	} {
		rec := c.get(path)
		mustStatus(t, rec, http.StatusOK)
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, wantType) {
			t.Errorf("%s Content-Type = %q, 期望包含 %s", path, ct, wantType)
		}
		if rec.Body.Len() < 200 {
			t.Errorf("%s 响应体过小: %d", path, rec.Body.Len())
		}
	}
	mustStatus(t, c.get("/static/not-exists.css"), http.StatusNotFound)

	// 媒体文件：不合法文件名一律 404
	for _, p := range []string{"/media/not-a-hash.png", "/media/../../go.mod", "/media/0123456789abcdef0123456789abcdef.exe"} {
		mustStatus(t, c.get(p), http.StatusNotFound)
	}
}

func TestPublicAPIV1(t *testing.T) {
	env := newTestEnv(t, true)
	c := env.client()

	// 健康检查
	health := c.get("/api/v1/health")
	mustStatus(t, health, http.StatusOK)
	if ct := health.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("health Content-Type = %q", ct)
	}
	h := decodeJSON(t, health)
	data, _ := h["data"].(map[string]any)
	if data["status"] != "ok" || data["service"] != "wmcms" || data["database"] != "ok" || data["version"] != "1.1.0" {
		t.Errorf("health 响应异常: %v", h)
	}

	// 文章列表
	list := c.get("/api/v1/articles")
	mustStatus(t, list, http.StatusOK)
	body := decodeJSON(t, list)
	items, _ := body["data"].([]any)
	meta, _ := body["meta"].(map[string]any)
	if len(items) != 5 {
		t.Errorf("API 列表应返回 5 篇已发布文章，得到 %d", len(items))
	}
	if numStr(meta["total"]) != "5" || numStr(meta["page"]) != "1" || numStr(meta["per_page"]) != "10" || numStr(meta["total_pages"]) != "1" {
		t.Errorf("分页 meta 异常: %v", meta)
	}
	if s := strings.Join(collectSlugs(items), ","); strings.Contains(s, "draft-theme-system") || strings.Contains(s, "next-multilingual-content") {
		t.Errorf("API 列表泄露未发布文章: %s", s)
	}

	// per_page 上限 50、下限 1，分页与筛选
	clamped := decodeJSON(t, c.get("/api/v1/articles?per_page=999&page=-3"))
	meta = clamped["meta"].(map[string]any)
	if numStr(meta["per_page"]) != "50" || numStr(meta["page"]) != "1" {
		t.Errorf("per_page/page 未按范围钳制: %v", meta)
	}
	small := decodeJSON(t, c.get("/api/v1/articles?per_page=2&page=2"))
	meta = small["meta"].(map[string]any)
	items = small["data"].([]any)
	if len(items) != 2 || numStr(meta["total_pages"]) != "3" || numStr(meta["page"]) != "2" {
		t.Errorf("第 2 页分页异常: len=%d meta=%v", len(items), meta)
	}
	filtered := decodeJSON(t, c.get("/api/v1/articles?category=engineering&tag=sqlite&sort=oldest&per_page=50"))
	items = filtered["data"].([]any)
	if len(items) != 2 {
		t.Errorf("按分类+标签筛选应得到 2 篇，实际 %d", len(items))
	}
	for _, it := range items {
		m := it.(map[string]any)
		if m["slug"] == "cms-data-modeling" {
			if tags, ok := m["tags"].([]any); !ok || len(tags) == 0 {
				t.Errorf("API 文章应内嵌标签: %v", m)
			}
		}
	}
	searched := decodeJSON(t, c.get("/api/v1/articles?q=SQLite&per_page=50"))
	searchedItems := searched["data"].([]any)
	searchedSlugs := strings.Join(collectSlugs(searchedItems), ",")
	if len(searchedItems) < 2 || !strings.Contains(searchedSlugs, "sqlite-for-small-cms") || !strings.Contains(searchedSlugs, "cms-data-modeling") {
		t.Errorf("API 搜索 SQLite 结果异常: %s", searchedSlugs)
	}
	if strings.Contains(searchedSlugs, "draft-theme-system") || strings.Contains(searchedSlugs, "next-multilingual-content") {
		t.Errorf("API 搜索不应泄露未发布文章: %s", searchedSlugs)
	}
	badSort := decodeJSON(t, c.get("/api/v1/articles?sort=invalid"))
	if badSort["meta"].(map[string]any)["sort"] != "newest" {
		t.Errorf("非法 sort 应回退为 newest: %v", badSort["meta"])
	}

	// 单篇文章
	one := c.get("/api/v1/articles/build-content-site-with-webmango")
	mustStatus(t, one, http.StatusOK)
	oneBody := decodeJSON(t, one)
	art := oneBody["data"].(map[string]any)
	if art["slug"] != "build-content-site-with-webmango" || art["title"] == "" || art["body"] == "" {
		t.Errorf("文章详情字段缺失: %v", art)
	}
	// 草稿与不存在 → JSON 404
	for _, slug := range []string{"draft-theme-system", "nope"} {
		rec := c.get("/api/v1/articles/" + slug)
		mustStatus(t, rec, http.StatusNotFound)
		errBody := decodeJSON(t, rec)
		if numStr(errBody["code"]) != "404" || errBody["message"] == "" {
			t.Errorf("API 404 响应格式异常: %v", errBody)
		}
	}

	// 分类、标签
	cats := decodeJSON(t, c.get("/api/v1/categories"))
	catItems := cats["data"].([]any)
	if len(catItems) != 4 {
		t.Errorf("分类数量 = %d, want 4", len(catItems))
	}
	tags := decodeJSON(t, c.get("/api/v1/tags"))
	if got := len(tags["data"].([]any)); got != 6 {
		t.Errorf("标签数量 = %d, want 6", got)
	}

	// 页面
	pg := c.get("/api/v1/pages/about")
	mustStatus(t, pg, http.StatusOK)
	if decodeJSON(t, pg)["data"].(map[string]any)["slug"] != "about" {
		t.Error("页面 slug 不符")
	}
	mustStatus(t, c.get("/api/v1/pages/privacy"), http.StatusNotFound)
	pg404 := c.get("/api/v1/pages/privacy")
	if numStr(decodeJSON(t, pg404)["code"]) != "404" {
		t.Error("草稿页面 API 应返回 JSON 404")
	}

	// 设置
	st := decodeJSON(t, c.get("/api/v1/settings"))
	stData := st["data"].(map[string]any)
	if stData["site_title"] == "" || stData["posts_per_page"] == "" {
		t.Errorf("设置响应异常: %v", stData)
	}

	// 未知 API 路径与不支持的方法
	for _, p := range []string{"/api/v1/unknown", "/api", "/api/v2/articles"} {
		rec := c.get(p)
		mustStatus(t, rec, http.StatusNotFound)
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s 错误响应应为 JSON，得到 %q", p, ct)
		}
		if numStr(decodeJSON(t, rec)["code"]) != "404" {
			t.Errorf("%s 错误响应格式异常", p)
		}
	}
	notAllowed := c.postForm("/api/v1/articles", nil)
	mustStatus(t, notAllowed, http.StatusMethodNotAllowed)
	if ct := notAllowed.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("405 响应应为 JSON，得到 %q", ct)
	}
}

func numStr(v any) string {
	switch n := v.(type) {
	case json.Number:
		return n.String()
	case string:
		return n
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	case int:
		return strconv.Itoa(n)
	default:
		return ""
	}
}

func collectSlugs(items []any) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if s, ok := m["slug"].(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
