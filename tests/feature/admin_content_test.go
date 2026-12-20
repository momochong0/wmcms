package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/schedule"
	"github.com/momochong0/wmcms/services"
)

func articleIDBySlug(t *testing.T, env *testEnv, slug string) int64 {
	t.Helper()
	var id int64
	if err := env.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id); err != nil {
		t.Fatalf("查询文章 %q 失败: %v", slug, err)
	}
	return id
}

func countCardTitles(body string) int {
	return strings.Count(body, `<h2 class="card-title">`)
}

func TestAdminCategoryAndArticleCRUD(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	admin := env.login("admin@example.com", "admin12345")

	// ---------- 分类 ----------
	formPage := admin.get("/admin/categories/create")
	mustStatus(t, formPage, http.StatusOK)
	csrf := csrfFrom(t, formPage)

	// 表单级校验失败：排序值非数字 → 422 并保留输入
	badSort := admin.postForm("/admin/categories", url.Values{
		"csrf_token": {csrf}, "name": {"工程实践"}, "slug": {"keep-me"}, "description": {"desc"}, "sort_order": {"abc"},
	})
	mustStatus(t, badSort, http.StatusUnprocessableEntity)
	mustContain(t, badSort, "排序值必须是", `value="keep-me"`, `value="工程实践"`)
	// 服务层校验失败：名称为空 → 422 并保留输入
	badCat := admin.postForm("/admin/categories", url.Values{
		"csrf_token": {csrf}, "name": {"  "}, "slug": {"keep-me"}, "description": {"desc"}, "sort_order": {"1"},
	})
	mustStatus(t, badCat, http.StatusUnprocessableEntity)
	mustContain(t, badCat, "分类名称不能为空", `value="keep-me"`, "保存失败，请检查下方标红的字段")

	created := admin.postForm("/admin/categories", url.Values{
		"csrf_token": {csrf}, "name": {"工程实践"}, "slug": {"engineering"},
		"description": {"Go 工程化"}, "sort_order": {"3"},
	})
	mustStatus(t, created, http.StatusSeeOther)
	if loc := created.Header().Get("Location"); loc != "/admin/categories" {
		t.Errorf("创建分类后跳转 = %q", loc)
	}
	list := admin.get("/admin/categories")
	mustStatus(t, list, http.StatusOK)
	mustContain(t, list, "工程实践", "engineering", "分类「工程实践」已创建")
	// Flash 只显示一次
	mustNotContain(t, admin.get("/admin/categories"), "分类「工程实践」已创建")

	cat, err := env.categories.GetBySlug(ctx, "engineering")
	if err != nil {
		t.Fatalf("分类未创建: %v", err)
	}
	if cat.SortOrder != 3 || cat.Description != "Go 工程化" {
		t.Errorf("分类字段异常: %+v", cat)
	}

	// 同 slug 自动追加 -2
	dup := admin.postForm("/admin/categories", url.Values{
		"csrf_token": {csrf}, "name": {"工程实践 副本"}, "slug": {"engineering"}, "description": {""}, "sort_order": {""},
	})
	mustStatus(t, dup, http.StatusSeeOther)
	dupCat, err := env.categories.GetBySlug(ctx, "engineering-2")
	if err != nil {
		t.Fatalf("重复 slug 应自动生成 engineering-2: %v", err)
	}

	// 更新分类
	editCat := admin.get(fmt.Sprintf("/admin/categories/%d/edit", dupCat.ID))
	mustStatus(t, editCat, http.StatusOK)
	mustContain(t, editCat, "编辑分类", "工程实践 副本")
	updCat := admin.postForm(fmt.Sprintf("/admin/categories/%d", dupCat.ID), url.Values{
		"csrf_token": {csrfFrom(t, editCat)}, "name": {"工程实践（改名）"}, "slug": {"engineering-2"},
		"description": {"新描述"}, "sort_order": {"9"},
	})
	mustStatus(t, updCat, http.StatusSeeOther)
	if updated, err := env.categories.GetByID(ctx, dupCat.ID); err != nil || updated.Name != "工程实践（改名）" || updated.SortOrder != 9 {
		t.Errorf("分类更新失败: %+v, %v", updated, err)
	}
	// 不存在分类的编辑页 → 404
	mustStatus(t, admin.get("/admin/categories/99999/edit"), http.StatusNotFound)

	// 删除第二个分类
	delCat := admin.postForm(fmt.Sprintf("/admin/categories/%d/delete", dupCat.ID), url.Values{"csrf_token": {csrf}})
	mustStatus(t, delCat, http.StatusSeeOther)
	if _, err := env.categories.GetByID(ctx, dupCat.ID); !errors.Is(err, services.ErrNotFound) {
		t.Errorf("分类应已删除，得到 err=%v", err)
	}
	// 删除不存在分类 → 带错误 Flash 跳回列表
	delMissing := admin.postForm("/admin/categories/99999/delete", url.Values{"csrf_token": {csrf}})
	mustStatus(t, delMissing, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/categories"), "分类不存在或已被删除")

	// ---------- 文章：创建草稿 ----------
	createPage := admin.get("/admin/articles/create")
	mustStatus(t, createPage, http.StatusOK)
	mustContain(t, createPage, "新建文章", "工程实践")
	csrf = csrfFrom(t, createPage)

	// 表单级校验：非法分类 ID 与时间格式
	badForm := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"保留的标题"}, "slug": {""}, "excerpt": {""}, "body": {"<p>x</p>"},
		"status": {"draft"}, "category_id": {"abc"}, "published_at": {"2026/01/01 10:00"}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, badForm, http.StatusUnprocessableEntity)
	mustContain(t, badForm, "请选择有效的分类", "发布时间格式不正确", "保留的标题")

	// 服务层校验：空标题、非法状态、非法封面
	badSvc := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"  "}, "slug": {""}, "excerpt": {""}, "body": {"<p>x</p>"},
		"status": {"weird"}, "category_id": {""}, "published_at": {""}, "tags": {""}, "cover_image": {"https://evil.example/x.png"},
	})
	mustStatus(t, badSvc, http.StatusUnprocessableEntity)
	mustContain(t, badSvc, "标题不能为空", "未知的文章状态", "封面图必须来自媒体库")

	store := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"My First Post"}, "slug": {""}, "excerpt": {""},
		"body": {"<p>Hello <strong>world</strong></p>"}, "status": {"draft"}, "cover_image": {""},
		"category_id": {strconv.FormatInt(cat.ID, 10)}, "published_at": {""}, "tags": {"Go, 测试，Go"},
	})
	mustStatus(t, store, http.StatusSeeOther)
	if loc := store.Header().Get("Location"); loc != "/admin/articles" {
		t.Errorf("创建文章后跳转 = %q", loc)
	}
	articleList := admin.get("/admin/articles")
	mustStatus(t, articleList, http.StatusOK)
	mustContain(t, articleList, "My First Post", "文章「My First Post」已创建", "草稿")
	// 列表筛选：关键词、状态
	mustContain(t, admin.get("/admin/articles?q=First"), "My First Post")
	mustNotContain(t, admin.get("/admin/articles?status=published"), "My First Post")
	mustContain(t, admin.get("/admin/articles?status=draft"), "My First Post")
	mustNotContain(t, admin.get("/admin/articles?q=zzzz-no-match"), "My First Post")

	artID := articleIDBySlug(t, env, "my-first-post")
	art, err := env.articles.GetByID(ctx, artID)
	if err != nil {
		t.Fatalf("文章未创建: %v", err)
	}
	if art.Status != models.StatusDraft || art.Slug != "my-first-post" {
		t.Errorf("文章状态或 slug 异常: %+v", art)
	}
	if art.Excerpt != "Hello world" {
		t.Errorf("空摘要应自动从正文提取，得到 %q", art.Excerpt)
	}
	if art.CategoryID == nil || *art.CategoryID != cat.ID || art.CategoryName != "工程实践" {
		t.Errorf("文章分类异常: %+v", art)
	}
	if art.AuthorID == nil || *art.AuthorID != env.adminID || art.AuthorName != "管理员" {
		t.Errorf("文章作者应记录为当前登录用户: %+v", art)
	}
	if len(art.Tags) != 2 || art.Tags[0].Name != "Go" || art.Tags[1].Name != "测试" {
		t.Errorf("标签应去重并拆分中文逗号: %+v", art.Tags)
	}
	if art.PublishedAt != nil {
		t.Errorf("草稿不应有发布时间: %v", art.PublishedAt)
	}

	// 草稿在前台与 API 均不可见；Feed 与 Sitemap 不包含
	mustStatus(t, env.client().get("/article/my-first-post"), http.StatusNotFound)
	mustStatus(t, env.client().get("/api/v1/articles/my-first-post"), http.StatusNotFound)
	for _, p := range []string{"/feed.xml", "/sitemap.xml"} {
		mustNotContain(t, env.client().get(p), "my-first-post")
	}

	// ---------- 文章：编辑并发布 ----------
	editPage := admin.get(fmt.Sprintf("/admin/articles/%d/edit", artID))
	mustStatus(t, editPage, http.StatusOK)
	mustContain(t, editPage, "编辑文章", "My First Post", `value="Go, 测试"`, "工程实践")
	editCSRF := csrfFrom(t, editPage)

	// 已发布但发布时间在未来 → 422
	future := time.Now().Add(72 * time.Hour).Format("2006-01-02T15:04")
	badPub := admin.postForm(fmt.Sprintf("/admin/articles/%d", artID), url.Values{
		"csrf_token": {editCSRF}, "title": {"不该保存的标题"}, "slug": {"my-first-post"}, "excerpt": {""},
		"body": {"<p>x</p>"}, "status": {"published"}, "category_id": {strconv.FormatInt(cat.ID, 10)},
		"published_at": {future}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, badPub, http.StatusUnprocessableEntity)
	mustContain(t, badPub, "已发布文章的发布时间不能晚于当前时间", "不该保存的标题")
	// 定时发布缺少未来时间 → 422
	badSched := admin.postForm(fmt.Sprintf("/admin/articles/%d", artID), url.Values{
		"csrf_token": {editCSRF}, "title": {"My First Post"}, "slug": {"my-first-post"}, "excerpt": {""},
		"body": {"<p>x</p>"}, "status": {"scheduled"}, "category_id": {""},
		"published_at": {""}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, badSched, http.StatusUnprocessableEntity)
	mustContain(t, badSched, "定时发布需要填写未来的发布时间")
	// 校验失败不应修改原文章
	if unchanged, _ := env.articles.GetByID(ctx, artID); unchanged.Title != "My First Post" || unchanged.Status != models.StatusDraft {
		t.Errorf("校验失败后文章被意外修改: %+v", unchanged)
	}

	cover := "/media/0123456789abcdef0123456789abcdef.png"
	before := time.Now().Add(-2 * time.Second)
	published := admin.postForm(fmt.Sprintf("/admin/articles/%d", artID), url.Values{
		"csrf_token": {editCSRF}, "title": {"My First Post Updated"}, "slug": {"my-first-post"}, "excerpt": {"手动摘要"},
		"body": {"<p>Hello <strong>world</strong></p>"}, "status": {"published"}, "category_id": {strconv.FormatInt(cat.ID, 10)},
		"published_at": {""}, "tags": {"Go, 发布"}, "cover_image": {cover},
	})
	mustStatus(t, published, http.StatusSeeOther)
	if loc := published.Header().Get("Location"); loc != fmt.Sprintf("/admin/articles/%d/edit", artID) {
		t.Errorf("更新文章后跳转 = %q", loc)
	}
	updated, err := env.articles.GetByID(ctx, artID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.StatusPublished || updated.PublishedAt == nil || updated.PublishedAt.Before(before) || updated.PublishedAt.After(time.Now().Add(2*time.Second)) {
		t.Errorf("已发布文章的发布时间应默认为当前时间: status=%s published_at=%v", updated.Status, updated.PublishedAt)
	}
	if updated.Title != "My First Post Updated" || updated.Excerpt != "手动摘要" || updated.CoverImage != cover {
		t.Errorf("文章更新字段异常: %+v", updated)
	}
	if updated.AuthorID == nil || *updated.AuthorID != env.adminID {
		t.Errorf("更新文章应保留原作者: %+v", updated.AuthorID)
	}
	if len(updated.Tags) != 2 || updated.Tags[0].Name != "Go" || updated.Tags[1].Name != "发布" {
		t.Errorf("更新后的标签异常: %+v", updated.Tags)
	}
	editAfter := admin.get(fmt.Sprintf("/admin/articles/%d/edit", artID))
	mustStatus(t, editAfter, http.StatusOK)
	mustContain(t, editAfter, "文章已更新", "在前台查看文章")

	// 前台、API、Feed、Sitemap、分类页均可见
	front := env.client().get("/article/my-first-post")
	mustStatus(t, front, http.StatusOK)
	mustContain(t, front, "My First Post Updated", "手动摘要", "<strong>world</strong>", cover, "发布", "工程实践")
	apiOne := env.client().get("/api/v1/articles/my-first-post")
	mustStatus(t, apiOne, http.StatusOK)
	if decodeJSON(t, apiOne)["data"].(map[string]any)["title"] != "My First Post Updated" {
		t.Error("API 未返回更新后的标题")
	}
	mustContain(t, env.client().get("/feed.xml"), "my-first-post", "My First Post Updated")
	mustContain(t, env.client().get("/sitemap.xml"), "/article/my-first-post")
	mustContain(t, env.client().get("/category/engineering"), `<h2 class="card-title"><a href="/article/my-first-post">My First Post Updated</a></h2>`)
	// 搜索可以搜到已发布文章
	searchRec := env.client().get("/search?q=Updated")
	mustStatus(t, searchRec, http.StatusOK)
	mustContain(t, searchRec, "My First Post Updated")

	// 编辑不存在的文章
	mustStatus(t, admin.get("/admin/articles/99999/edit"), http.StatusNotFound)
	mustStatus(t, admin.postForm("/admin/articles/99999", url.Values{
		"csrf_token": {editCSRF}, "title": {"x"}, "status": {"draft"},
	}), http.StatusNotFound)

	// ---------- Slug 唯一性与中文回退 ----------
	csrf = pageCSRF(t, admin, "/admin/articles/create")
	conflict := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"Another Post"}, "slug": {"my-first-post"}, "excerpt": {"x"},
		"body": {"<p>另一篇</p>"}, "status": {"draft"}, "category_id": {""}, "published_at": {""}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, conflict, http.StatusSeeOther)
	secondID := articleIDBySlug(t, env, "my-first-post-2")
	second, _ := env.articles.GetByID(ctx, secondID)
	if second == nil || second.Title != "Another Post" {
		t.Fatalf("冲突 slug 文章创建异常: %+v", second)
	}

	cn := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"纯中文标题测试"}, "slug": {""}, "excerpt": {""},
		"body": {"<p>中文正文内容</p>"}, "status": {"draft"}, "category_id": {""}, "published_at": {""}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, cn, http.StatusSeeOther)
	var cnSlug string
	if err := env.db.QueryRow(`SELECT slug FROM articles WHERE title = ?`, "纯中文标题测试").Scan(&cnSlug); err != nil {
		t.Fatalf("中文标题文章未创建: %v", err)
	}
	if !regexp.MustCompile(`^article-[0-9a-f]{8}$`).MatchString(cnSlug) {
		t.Errorf("中文标题应生成哈希 slug，得到 %q", cnSlug)
	}

	// ---------- 定时 → 立即发布（空发布时间应改为当前时间而不是保留未来时间） ----------
	csrf = pageCSRF(t, admin, "/admin/articles/create")
	schedTime := time.Now().Add(2 * time.Hour).Format("2006-01-02T15:04")
	schedCreate := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"Scheduled Post"}, "slug": {"scheduled-post"}, "excerpt": {"定时摘要"},
		"body": {"<p>定时正文</p>"}, "status": {"scheduled"}, "category_id": {""}, "published_at": {schedTime}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, schedCreate, http.StatusSeeOther)
	schedID := articleIDBySlug(t, env, "scheduled-post")
	if got, _ := env.articles.GetByID(ctx, schedID); got.Status != models.StatusScheduled || got.PublishedAt == nil || !got.PublishedAt.After(time.Now()) {
		t.Fatalf("定时文章状态异常: %+v", got)
	}
	mustStatus(t, env.client().get("/article/scheduled-post"), http.StatusNotFound)

	schedEdit := admin.get(fmt.Sprintf("/admin/articles/%d/edit", schedID))
	mustStatus(t, schedEdit, http.StatusOK)
	schedCSRF := csrfFrom(t, schedEdit)
	publishNow := admin.postForm(fmt.Sprintf("/admin/articles/%d", schedID), url.Values{
		"csrf_token": {schedCSRF}, "title": {"Scheduled Post"}, "slug": {"scheduled-post"}, "excerpt": {"定时摘要"},
		"body": {"<p>定时正文</p>"}, "status": {"published"}, "category_id": {""}, "published_at": {""}, "tags": {""}, "cover_image": {""},
	})
	mustStatus(t, publishNow, http.StatusSeeOther)
	nowPublished, _ := env.articles.GetByID(ctx, schedID)
	if nowPublished == nil || nowPublished.Status != models.StatusPublished || nowPublished.PublishedAt == nil || nowPublished.PublishedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("定时文章改为立即发布后发布时间应重置为当前时间: %+v", nowPublished)
	}
	mustStatus(t, env.client().get("/article/scheduled-post"), http.StatusOK)

	// ---------- 删除文章专用（My First Post） ----------
	delCSRF := pageCSRF(t, admin, "/admin/articles")
	del := admin.postForm(fmt.Sprintf("/admin/articles/%d/delete", artID), url.Values{"csrf_token": {delCSRF}})
	mustStatus(t, del, http.StatusSeeOther)
	if loc := del.Header().Get("Location"); loc != "/admin/articles" {
		t.Errorf("删除文章后跳转 = %q", loc)
	}
	mustContain(t, admin.get("/admin/articles"), "文章已删除")
	if _, err := env.articles.GetByID(ctx, artID); !errors.Is(err, services.ErrNotFound) {
		t.Errorf("文章应已删除，err=%v", err)
	}
	mustStatus(t, env.client().get("/article/my-first-post"), http.StatusNotFound)
	mustStatus(t, env.client().get("/api/v1/articles/my-first-post"), http.StatusNotFound)
	// 删除不存在的文章 → 错误 Flash
	mustStatus(t, admin.postForm("/admin/articles/99999/delete", url.Values{"csrf_token": {delCSRF}}), http.StatusSeeOther)
	mustContain(t, admin.get("/admin/articles"), "文章不存在或已被删除")

	// ---------- 删除分类：文章变为未分类但保留 ----------
	catCSRF := pageCSRF(t, admin, "/admin/categories")
	mustStatus(t, admin.postForm(fmt.Sprintf("/admin/categories/%d/delete", cat.ID), url.Values{"csrf_token": {catCSRF}}), http.StatusSeeOther)
	mustStatus(t, env.client().get("/category/engineering"), http.StatusNotFound)
	orphan, err := env.articles.GetByID(ctx, secondID)
	if err != nil {
		t.Fatalf("删除分类不应删除文章: %v", err)
	}
	if orphan.CategoryID != nil || orphan.CategoryName != "" {
		t.Errorf("删除分类后文章分类应为空: %+v", orphan)
	}
}

func TestAdminPageAndSettingsCRUD(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, true) // 使用示例数据（5 篇已发布文章）验证每页条数设置
	admin := env.login("admin@example.com", "admin12345")

	// ---------- 页面 ----------
	csrf := pageCSRF(t, admin, "/admin/pages/create")
	// 表单级校验：排序值非数字
	badSortPage := admin.postForm("/admin/pages", url.Values{
		"csrf_token": {csrf}, "title": {"保留标题"}, "slug": {"x"}, "body": {"<p>x</p>"}, "status": {"published"}, "sort_order": {"abc"},
	})
	mustStatus(t, badSortPage, http.StatusUnprocessableEntity)
	mustContain(t, badSortPage, "排序值必须是", `value="保留标题"`)
	// 服务层校验：标题为空与非法状态
	badPage := admin.postForm("/admin/pages", url.Values{
		"csrf_token": {csrf}, "title": {""}, "slug": {"x"}, "body": {"<p>x</p>"}, "status": {"weird"}, "sort_order": {"1"},
	})
	mustStatus(t, badPage, http.StatusUnprocessableEntity)
	mustContain(t, badPage, "页面标题不能为空", "未知的页面状态")

	createPage := admin.postForm("/admin/pages", url.Values{
		"csrf_token": {csrf}, "title": {"关于我们"}, "slug": {"about-us"}, "body": {"<p>我们是 <strong>wmcms</strong></p>"},
		"status": {"published"}, "show_in_nav": {"1"}, "sort_order": {"5"},
	})
	mustStatus(t, createPage, http.StatusSeeOther)
	if loc := createPage.Header().Get("Location"); loc != "/admin/pages" {
		t.Errorf("创建页面后跳转 = %q", loc)
	}
	pageList := admin.get("/admin/pages")
	mustStatus(t, pageList, http.StatusOK)
	mustContain(t, pageList, "关于我们", "页面「关于我们」已创建", "/page/about-us")

	frontPage := env.client().get("/page/about-us")
	mustStatus(t, frontPage, http.StatusOK)
	mustContain(t, frontPage, "关于我们", "<strong>wmcms</strong>")
	home := env.client().get("/")
	mustContain(t, home, `/page/about-us`, "关于我们")
	mustContain(t, env.client().get("/sitemap.xml"), "/page/about-us")
	apiPage := env.client().get("/api/v1/pages/about-us")
	mustStatus(t, apiPage, http.StatusOK)

	var pageID int64
	if err := env.db.QueryRow(`SELECT id FROM pages WHERE slug = 'about-us'`).Scan(&pageID); err != nil {
		t.Fatalf("页面未创建: %v", err)
	}
	editRec := admin.get(fmt.Sprintf("/admin/pages/%d/edit", pageID))
	mustStatus(t, editRec, http.StatusOK)
	mustContain(t, editRec, "编辑页面", "关于我们", `value="about-us"`, `value="1" checked`)

	// 更新页面：取消导航显示
	upd := admin.postForm(fmt.Sprintf("/admin/pages/%d", pageID), url.Values{
		"csrf_token": {csrfFrom(t, editRec)}, "title": {"关于我们（更新）"}, "slug": {"about-us"},
		"body": {"<p>更新后的内容</p>"}, "status": {"published"}, "sort_order": {"5"},
	})
	mustStatus(t, upd, http.StatusSeeOther)
	if loc := upd.Header().Get("Location"); loc != fmt.Sprintf("/admin/pages/%d/edit", pageID) {
		t.Errorf("更新页面后跳转 = %q", loc)
	}
	updatedPage := env.client().get("/page/about-us")
	mustStatus(t, updatedPage, http.StatusOK)
	mustContain(t, updatedPage, "关于我们（更新）", "更新后的内容")
	mustNotContain(t, env.client().get("/"), `/page/about-us`)
	// 不存在的页面
	mustStatus(t, admin.get("/admin/pages/99999/edit"), http.StatusNotFound)
	mustStatus(t, admin.postForm("/admin/pages/99999", url.Values{"csrf_token": {csrf}, "title": {"x"}, "status": {"draft"}}), http.StatusNotFound)

	// 草稿页面不可访问；删除页面
	csrf = pageCSRF(t, admin, "/admin/pages/create")
	draftPage := admin.postForm("/admin/pages", url.Values{
		"csrf_token": {csrf}, "title": {"隐私政策草稿"}, "slug": {"privacy-draft"}, "body": {"<p>draft</p>"},
		"status": {"draft"}, "sort_order": {"1"},
	})
	mustStatus(t, draftPage, http.StatusSeeOther)
	mustStatus(t, env.client().get("/page/privacy-draft"), http.StatusNotFound)
	delCSRF := pageCSRF(t, admin, "/admin/pages")
	mustStatus(t, admin.postForm(fmt.Sprintf("/admin/pages/%d/delete", pageID), url.Values{"csrf_token": {delCSRF}}), http.StatusSeeOther)
	mustContain(t, admin.get("/admin/pages"), "页面已删除")
	mustStatus(t, env.client().get("/page/about-us"), http.StatusNotFound)
	mustStatus(t, admin.postForm("/admin/pages/99999/delete", url.Values{"csrf_token": {delCSRF}}), http.StatusSeeOther)
	mustContain(t, admin.get("/admin/pages"), "页面不存在或已被删除")

	// ---------- 站点设置 ----------
	settingsPage := admin.get("/admin/settings")
	mustStatus(t, settingsPage, http.StatusOK)
	mustContain(t, settingsPage, "站点设置", "站点标题", "每页文章数")
	settingsCSRF := csrfFrom(t, settingsPage)

	values := url.Values{
		"csrf_token":       {settingsCSRF},
		"site_title":       {"芒果小站"},
		"site_tagline":     {"记录 Go 与内容工程"},
		"site_description": {"一个基于 webmango 的内容管理站点"},
		"site_keywords":    {"wmcms,webmango,Go"},
		"footer_text":      {"© 2026 芒果小站"},
		"contact_email":    {"hello@example.com"},
		"icp_record":       {"京ICP备12345678号"},
		"default_author":   {"小编"},
		"posts_per_page":   {"2"},
	}
	saved := admin.postForm("/admin/settings", values)
	mustStatus(t, saved, http.StatusSeeOther)
	if loc := saved.Header().Get("Location"); loc != "/admin/settings" {
		t.Errorf("保存设置后跳转 = %q", loc)
	}
	afterSave := admin.get("/admin/settings")
	mustStatus(t, afterSave, http.StatusOK)
	mustContain(t, afterSave, "站点设置已保存", "芒果小站", "hello@example.com")
	mustNotContain(t, admin.get("/admin/settings"), "站点设置已保存") // Flash 只显示一次

	// 前台立即反映新设置
	home = env.client().get("/")
	mustStatus(t, home, http.StatusOK)
	mustContain(t, home, "芒果小站", "记录 Go 与内容工程", "一个基于 webmango 的内容管理站点", "© 2026 芒果小站", "hello@example.com", "京ICP备12345678号")
	// API 返回更新后的公开设置
	apiSettings := decodeJSON(t, env.client().get("/api/v1/settings"))
	apiSet := apiSettings["data"].(map[string]any)
	if apiSet["site_title"] != "芒果小站" || apiSet["posts_per_page"] != "2" {
		t.Errorf("API 设置未更新: %v", apiSet)
	}

	// 每页 2 篇：首页只显示 2 张卡片并出现分页
	if got := countCardTitles(home.Body.String()); got != 2 {
		t.Errorf("posts_per_page=2 时首页应只有 2 张文章卡片，实际 %d", got)
	}
	mustContain(t, home, `class="pagination"`, "下一页", "page=2")
	p2 := env.client().get("/?page=2")
	mustStatus(t, p2, http.StatusOK)
	if got := countCardTitles(p2.Body.String()); got != 2 {
		t.Errorf("第 2 页应有 2 张卡片，实际 %d", got)
	}
	pLast := env.client().get("/?page=3")
	mustStatus(t, pLast, http.StatusOK)
	if got := countCardTitles(pLast.Body.String()); got != 1 {
		t.Errorf("第 3 页应有 1 张卡片，实际 %d", got)
	}
	pOverflow := env.client().get("/?page=999")
	mustStatus(t, pOverflow, http.StatusOK)
	if got := countCardTitles(pOverflow.Body.String()); got != 1 {
		t.Errorf("越界页码应回退到最后一页（1 张卡片），实际 %d", got)
	}
	// 分页链接保留排序参数
	sorted := env.client().get("/articles?sort=popular")
	mustStatus(t, sorted, http.StatusOK)
	mustContain(t, sorted, "sort=popular")

	// 设置校验：多字段错误 → 422 且不写入数据库
	badVals := url.Values{
		"csrf_token":       {settingsCSRF},
		"site_title":       {""},
		"site_tagline":     {""},
		"site_description": {""},
		"site_keywords":    {""},
		"footer_text":      {""},
		"contact_email":    {"not-an-email"},
		"icp_record":       {""},
		"default_author":   {""},
		"posts_per_page":   {"999"},
	}
	badSettings := admin.postForm("/admin/settings", badVals)
	mustStatus(t, badSettings, http.StatusUnprocessableEntity)
	mustContain(t, badSettings, "站点标题不能为空", "联系邮箱格式不正确", "每页文章数必须是 1–50 之间的整数")
	if title, _ := env.settings.Get(ctx, "site_title"); title != "芒果小站" {
		t.Errorf("校验失败不应覆盖已保存设置，当前 site_title=%q", title)
	}
	if n, _ := env.settings.Get(ctx, "contact_email"); n != "hello@example.com" {
		t.Errorf("校验失败不应覆盖联系邮箱，当前 %q", n)
	}
	// 每页条数为非数字也报错
	badVals.Set("site_title", "x")
	badVals.Set("contact_email", "")
	badVals.Set("posts_per_page", "many")
	mustContain(t, admin.postForm("/admin/settings", badVals), "每页文章数必须是 1–50 之间的整数")
}

func makePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 31, G: 111, B: 235, A: 255})
	img.Set(1, 0, color.RGBA{R: 15, G: 118, B: 110, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestAdminMediaUploadAndServe(t *testing.T) {
	env := newTestEnv(t, false)
	admin := env.login("admin@example.com", "admin12345")

	mediaPage := admin.get("/admin/media")
	mustStatus(t, mediaPage, http.StatusOK)
	mustContain(t, mediaPage, "媒体库", "上传图片", "multipart/form-data")
	csrf := csrfFrom(t, mediaPage)

	// 缺少 CSRF → 403
	noCSRF := admin.postMultipart("/admin/media", url.Values{}, uploadFile{field: "file", filename: "a.png", content: makePNG(t)})
	mustStatus(t, noCSRF, http.StatusForbidden)

	// 未选择文件 → 422
	noFile := admin.postMultipart("/admin/media", url.Values{"csrf_token": {csrf}})
	mustStatus(t, noFile, http.StatusUnprocessableEntity)
	mustContain(t, noFile, "请选择要上传的图片文件")

	// 非图片内容 → 422（按内容嗅探拒绝）
	notImage := admin.postMultipart("/admin/media", url.Values{"csrf_token": {csrf}},
		uploadFile{field: "file", filename: "note.txt", content: []byte("hello, this is not an image")})
	mustStatus(t, notImage, http.StatusUnprocessableEntity)
	mustContain(t, notImage, "仅支持 JPG、PNG、GIF、WebP 格式的图片")
	if list, _ := env.media.List(context.Background()); len(list) != 0 {
		t.Fatalf("非法上传不应写入数据库: %+v", list)
	}

	// 上传合法 PNG
	pngData := makePNG(t)
	uploaded := admin.postMultipart("/admin/media", url.Values{"csrf_token": {csrf}},
		uploadFile{field: "file", filename: `C:\fakepath\封面 Cover.PNG`, content: pngData})
	mustStatus(t, uploaded, http.StatusSeeOther)
	if loc := uploaded.Header().Get("Location"); loc != "/admin/media" {
		t.Errorf("上传后跳转 = %q", loc)
	}
	mediaList := admin.get("/admin/media")
	mustStatus(t, mediaList, http.StatusOK)
	mustContain(t, mediaList, "已上传", "封面 Cover.PNG", "图片「封面 Cover.PNG」已上传")

	list, err := env.media.List(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("媒体列表异常: %+v, %v", list, err)
	}
	m := list[0]
	if !regexp.MustCompile(`^[a-f0-9]{32}\.png$`).MatchString(m.Filename) {
		t.Errorf("媒体文件名应为 32 位十六进制随机名 + 扩展名，得到 %q", m.Filename)
	}
	if m.OriginalName != "封面 Cover.PNG" || m.Mime != "image/png" || int(m.Size) != len(pngData) {
		t.Errorf("媒体元数据异常: %+v", m)
	}
	if m.UploadedBy == nil || *m.UploadedBy != env.adminID {
		t.Errorf("媒体上传者应记录为当前用户: %+v", m.UploadedBy)
	}
	diskPath := filepath.Join(env.uploadsDir, m.Filename)
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("上传文件未写入磁盘 %s: %v", diskPath, err)
	}

	// 通过 /media/<filename> 访问
	served := env.client().get(m.URL())
	mustStatus(t, served, http.StatusOK)
	if ct := served.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Errorf("媒体响应 Content-Type = %q", ct)
	}
	if cc := served.Header().Get("Cache-Control"); cc != "public, max-age=604800" {
		t.Errorf("媒体缓存头 = %q", cc)
	}
	if !bytes.Equal(served.Body.Bytes(), pngData) {
		t.Error("返回的媒体内容与上传内容不一致")
	}

	// 用媒体作为文章封面
	createCSRF := pageCSRF(t, admin, "/admin/articles/create")
	created := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {createCSRF}, "title": {"带封面的文章"}, "slug": {"with-cover"}, "excerpt": {"封面测试"},
		"body": {"<p>cover</p>"}, "status": {"published"}, "category_id": {""}, "published_at": {""},
		"tags": {""}, "cover_image": {m.URL()},
	})
	mustStatus(t, created, http.StatusSeeOther)
	front := env.client().get("/article/with-cover")
	mustStatus(t, front, http.StatusOK)
	mustContain(t, front, `<img src="`+m.URL()+`"`, "带封面的文章")
	// 编辑页封面下拉包含该媒体
	artID := articleIDBySlug(t, env, "with-cover")
	mustContain(t, admin.get(fmt.Sprintf("/admin/articles/%d/edit", artID)), m.URL(), "封面 Cover.PNG")

	// 删除媒体：记录与磁盘文件同时删除
	delCSRF := pageCSRF(t, admin, "/admin/media")
	del := admin.postForm(fmt.Sprintf("/admin/media/%d/delete", m.ID), url.Values{"csrf_token": {delCSRF}})
	mustStatus(t, del, http.StatusSeeOther)
	mustContain(t, admin.get("/admin/media"), "图片已删除")
	if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
		t.Errorf("删除媒体后磁盘文件应被移除，stat err=%v", err)
	}
	mustStatus(t, env.client().get(m.URL()), http.StatusNotFound)
	if remaining, _ := env.media.List(context.Background()); len(remaining) != 0 {
		t.Errorf("媒体记录应已删除: %+v", remaining)
	}
	// 删除不存在的媒体 → 错误 Flash
	mustStatus(t, admin.postForm("/admin/media/99999/delete", url.Values{"csrf_token": {delCSRF}}), http.StatusSeeOther)
	mustContain(t, admin.get("/admin/media"), "媒体不存在或已被删除")
}

func TestAdminProfilePassword(t *testing.T) {
	env := newTestEnv(t, false)
	admin := env.login("admin@example.com", "admin12345")

	profile := admin.get("/admin/profile")
	mustStatus(t, profile, http.StatusOK)
	mustContain(t, profile, "个人资料", "admin@example.com", "管理员", "修改密码")
	csrf := csrfFrom(t, profile)

	// 两次新密码不一致
	mismatch := admin.postForm("/admin/profile/password", url.Values{
		"csrf_token": {csrf}, "current_password": {"admin12345"}, "password": {"newpass1234"}, "password_confirm": {"newpass5678"},
	})
	mustStatus(t, mismatch, http.StatusUnprocessableEntity)
	mustContain(t, mismatch, "两次输入的新密码不一致")

	// 当前密码错误
	wrongCurrent := admin.postForm("/admin/profile/password", url.Values{
		"csrf_token": {csrf}, "current_password": {"wrong-current"}, "password": {"newpass1234"}, "password_confirm": {"newpass1234"},
	})
	mustStatus(t, wrongCurrent, http.StatusUnprocessableEntity)
	mustContain(t, wrongCurrent, "当前密码不正确")

	// 新密码过短
	short := admin.postForm("/admin/profile/password", url.Values{
		"csrf_token": {csrf}, "current_password": {"admin12345"}, "password": {"short"}, "password_confirm": {"short"},
	})
	mustStatus(t, short, http.StatusUnprocessableEntity)
	mustContain(t, short, "密码至少需要 8 位")

	// 成功修改
	okRec := admin.postForm("/admin/profile/password", url.Values{
		"csrf_token": {csrf}, "current_password": {"admin12345"}, "password": {"newpass1234"}, "password_confirm": {"newpass1234"},
	})
	mustStatus(t, okRec, http.StatusSeeOther)
	if loc := okRec.Header().Get("Location"); loc != "/admin/profile" {
		t.Errorf("修改密码后跳转 = %q", loc)
	}
	mustContain(t, admin.get("/admin/profile"), "密码已更新")

	// 旧密码失效、新密码可登录
	oldLogin := env.client()
	page := oldLogin.get("/admin/login")
	mustStatus(t, page, http.StatusOK)
	oldTry := oldLogin.postForm("/admin/login", url.Values{
		"csrf_token": {csrfFrom(t, page)}, "email": {"admin@example.com"}, "password": {"admin12345"},
	})
	mustStatus(t, oldTry, http.StatusUnauthorized)
	mustContain(t, oldTry, "邮箱或密码错误")

	fresh := env.login("admin@example.com", "newpass1234")
	mustStatus(t, fresh.get("/admin"), http.StatusOK)
}

func TestScheduledPublishingEndToEnd(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	admin := env.login("admin@example.com", "admin12345")

	csrf := pageCSRF(t, admin, "/admin/articles/create")
	// 1) 2 小时后发布的定时文章
	near := time.Now().Add(2 * time.Hour).Format("2006-01-02T15:04")
	rec := admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"定时发布测试"}, "slug": {"scheduled-e2e"}, "excerpt": {"到期后自动发布"},
		"body": {"<p>未来的文章</p>"}, "status": {"scheduled"}, "category_id": {""}, "published_at": {near},
		"tags": {"Go, 定时"}, "cover_image": {""},
	})
	mustStatus(t, rec, http.StatusSeeOther)
	nearID := articleIDBySlug(t, env, "scheduled-e2e")
	// 2) 5 小时后发布的定时文章（本轮不应被派发）
	far := time.Now().Add(5 * time.Hour).Format("2006-01-02T15:04")
	rec = admin.postForm("/admin/articles", url.Values{
		"csrf_token": {csrf}, "title": {"稍后发布"}, "slug": {"scheduled-later"}, "excerpt": {"稍后"},
		"body": {"<p>更晚的文章</p>"}, "status": {"scheduled"}, "category_id": {""}, "published_at": {far},
		"tags": {""}, "cover_image": {""},
	})
	mustStatus(t, rec, http.StatusSeeOther)
	farID := articleIDBySlug(t, env, "scheduled-later")

	// 未到期：前台不可见，调度不派发
	mustStatus(t, env.client().get("/article/scheduled-e2e"), http.StatusNotFound)
	results := env.kernel.RunOnce(ctx, time.Now())
	assertNoTaskError(t, results)
	if got := results[0].Summary; !strings.Contains(got, "没有到期") {
		t.Errorf("未到期时 publish-scheduled 摘要 = %q", got)
	}
	if stats, _ := env.queue.Stats(ctx); stats.Total != 0 {
		t.Errorf("未到期时不应有队列任务: %+v", stats)
	}

	// 模拟 2.5 小时后：调度任务发现 1 篇到期文章并派发队列任务
	results = env.kernel.RunOnce(ctx, time.Now().Add(150*time.Minute))
	assertNoTaskError(t, results)
	if got := results[0].Summary; !strings.Contains(got, "1 篇到期文章") || !strings.Contains(got, "已派发 1 个") {
		t.Errorf("到期后 publish-scheduled 摘要 = %q", got)
	}
	stats, err := env.queue.Stats(ctx)
	if err != nil || stats.Pending != 1 || stats.Total != 1 {
		t.Fatalf("应派发 1 个队列任务: %+v, %v", stats, err)
	}
	recent, err := env.queue.Recent(ctx, 5)
	if err != nil || len(recent) != 1 || recent[0].Name != "article.publish" {
		t.Fatalf("队列任务名称异常: %+v, %v", recent, err)
	}
	if !strings.Contains(recent[0].Payload, strconv.FormatInt(nearID, 10)) {
		t.Errorf("队列负载应包含文章 ID %d: %s", nearID, recent[0].Payload)
	}
	// 仅派发、尚未消费：文章仍为 scheduled
	if before, _ := env.articles.GetByID(ctx, nearID); before.Status != models.StatusScheduled {
		t.Errorf("任务消费前文章应保持 scheduled: %s", before.Status)
	}
	// 再次运行调度不会重复派发（文章尚未发布仍是 scheduled，但队列里已有 pending 任务）
	// 注意：真实常驻进程中两次调度间隔 60s，这里验证 RunOnce 本身按到期时间筛选。
	// 先消费队列任务
	work, err := env.queue.WorkOnce(ctx)
	if err != nil {
		t.Fatalf("WorkOnce: %v", err)
	}
	if !work.Processed || work.Err != nil || work.Failed {
		t.Fatalf("article.publish 任务应执行成功: %+v", work)
	}
	if stats, _ := env.queue.Stats(ctx); stats.Total != 0 {
		t.Errorf("成功任务应出队: %+v", stats)
	}
	published, err := env.articles.GetByID(ctx, nearID)
	if err != nil {
		t.Fatal(err)
	}
	if published.Status != models.StatusPublished || published.PublishedAt == nil || published.PublishedAt.After(time.Now().Add(time.Second)) {
		t.Errorf("到期文章应被发布且发布时间不晚于当前时间: %+v", published)
	}
	// 另一篇未到期文章不受影响
	if later, _ := env.articles.GetByID(ctx, farID); later.Status != models.StatusScheduled {
		t.Errorf("未到期文章不应被发布: %s", later.Status)
	}

	// 发布后前台、API、Feed、Sitemap 均可见
	front := env.client().get("/article/scheduled-e2e")
	mustStatus(t, front, http.StatusOK)
	mustContain(t, front, "定时发布测试", "未来的文章", "定时")
	mustStatus(t, env.client().get("/api/v1/articles/scheduled-e2e"), http.StatusOK)
	mustContain(t, env.client().get("/feed.xml"), "scheduled-e2e")
	mustContain(t, env.client().get("/sitemap.xml"), "/article/scheduled-e2e")
	mustStatus(t, env.client().get("/article/scheduled-later"), http.StatusNotFound)

	// 空队列再消费应无任务
	if res, err := env.queue.WorkOnce(ctx); err != nil || res.Processed {
		t.Errorf("空队列不应领到任务: %+v, %v", res, err)
	}
	// 幂等：PublishScheduled 对已发布文章应返回 false
	if changed, err := env.articles.PublishScheduled(ctx, nearID); err != nil || changed {
		t.Errorf("重复发布应返回 changed=false: changed=%v err=%v", changed, err)
	}
}

func assertNoTaskError(t *testing.T, results []schedule.Result) {
	t.Helper()
	if len(results) == 0 {
		t.Fatal("调度结果不应为空")
	}
	for _, r := range results {
		if r.Err != nil {
			t.Fatalf("定时任务 %s 执行失败: %v", r.Name, r.Err)
		}
	}
}
