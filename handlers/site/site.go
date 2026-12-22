// Package site 实现 wmcms 的公开站点页面：首页、文章、分类、标签、搜索、独立页面与 404。
package site

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
)

// Handler 聚合公开站点处理器所需的依赖。
type Handler struct {
	publicURL, whatsapp string
	render              *render.Renderer
	articles            *services.Articles
	categories          *services.Categories
	tags                *services.Tags
	pages               *services.Pages
	settings            *services.Settings
	media               *services.Media
	products            *services.Products
	inquiries           *services.Inquiries
	notifications       *services.Notifications
	logger              *webman.Logger
}

// New 创建公开站点处理器。
func New(r *render.Renderer, articles *services.Articles, categories *services.Categories, tags *services.Tags, pages *services.Pages, settings *services.Settings, media *services.Media, logger *webman.Logger, products *services.Products, inquiries *services.Inquiries, notifications *services.Notifications, publicURL, whatsapp string) *Handler {
	return &Handler{
		publicURL: strings.TrimRight(publicURL, "/"), whatsapp: whatsapp, render: r, products: products, inquiries: inquiries, notifications: notifications,
		articles:   articles,
		categories: categories,
		tags:       tags,
		pages:      pages,
		settings:   settings,
		media:      media,
		logger:     logger,
	}
}

func normalizeSort(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "oldest", "popular":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "newest"
	}
}

// renderList 渲染文章列表类页面（首页、全部文章、分类、标签、搜索）。
func (h *Handler) renderList(c *webman.Context, mode string, f services.ArticleFilter, heading, subheading, baseURL string) error {
	ctx := c.Request.Context()
	perPage := h.settings.Int(ctx, "posts_per_page", 6)
	if perPage < 1 {
		perPage = 6
	}
	if perPage > 24 {
		perPage = 24
	}
	f.PublishedOnly = true
	f.PerPage = perPage
	f.Page = c.QueryInt("page", 1)

	list, err := h.articles.List(ctx, f)
	if err != nil {
		return err
	}
	pg := render.Paginate(baseURL, list.Page, list.PerPage, list.Total)
	if pg.Page != list.Page {
		// 请求的页码超出范围时按最后一页重新查询，保证列表与分页条一致。
		f.Page = pg.Page
		list, err = h.articles.List(ctx, f)
		if err != nil {
			return err
		}
		pg = render.Paginate(baseURL, list.Page, list.PerPage, list.Total)
	}

	cats, err := h.categories.List(ctx)
	if err != nil {
		return err
	}
	tags, err := h.tags.List(ctx)
	if err != nil {
		return err
	}
	popular, err := h.articles.List(ctx, services.ArticleFilter{PublishedOnly: true, Page: 1, PerPage: 5, Sort: "popular"})
	if err != nil {
		return err
	}

	title := heading
	if mode == "home" {
		title = ""
	}
	data := render.Data{
		"PageTitle":      title,
		"Heading":        heading,
		"Subheading":     subheading,
		"IsHome":         mode == "home",
		"Mode":           mode,
		"Query":          f.Query,
		"Sort":           f.Sort,
		"Articles":       list.Items,
		"Total":          list.Total,
		"Categories":     cats,
		"Tags":           tags,
		"Popular":        popular.Items,
		"Pagination":     pg,
		"Canonical":      baseURL,
		"ActiveCategory": f.CategorySlug,
		"ActiveTag":      f.TagSlug,
	}
	if f.Sort == "" {
		data["Sort"] = "newest"
	}
	if subheading != "" {
		data["MetaDescription"] = render.Excerpt(subheading, 160)
	}
	return h.render.Public(c, http.StatusOK, "list", data)
}

// Home 首页：站点介绍 + 最新文章分页列表。
func (h *Handler) Home(c *webman.Context) error {
	return h.renderList(c, "home", services.ArticleFilter{Sort: "newest"}, "", "", "/")
}

// ListAll 全部已发布文章，可按 sort=newest|oldest|popular 排序。
func (h *Handler) ListAll(c *webman.Context) error {
	sort := normalizeSort(c.Query("sort"))
	base := "/articles"
	if sort != "newest" {
		base = render.WithQuery("/articles", "sort", sort)
	}
	return h.renderList(c, "articles", services.ArticleFilter{Sort: sort}, "全部文章", "按发布时间浏览站点已发布的全部文章。", base)
}

// Category 分类归档页。
func (h *Handler) Category(c *webman.Context) error {
	ctx := c.Request.Context()
	cat, err := h.categories.GetBySlug(ctx, c.Param("slug"))
	if errors.Is(err, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if err != nil {
		return err
	}
	return h.renderList(c, "category", services.ArticleFilter{CategorySlug: cat.Slug}, cat.Name, cat.Description, "/category/"+url.PathEscape(cat.Slug))
}

// Tag 标签归档页。
func (h *Handler) Tag(c *webman.Context) error {
	ctx := c.Request.Context()
	tag, err := h.tags.GetBySlug(ctx, c.Param("slug"))
	if errors.Is(err, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if err != nil {
		return err
	}
	return h.renderList(c, "tag", services.ArticleFilter{TagSlug: tag.Slug}, "#"+tag.Name, "带有该标签的全部文章。", "/tag/"+url.PathEscape(tag.Slug))
}

// Search 文章搜索页（在标题、摘要与正文中做 LIKE 匹配）。
func (h *Handler) Search(c *webman.Context) error {
	q := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(q) > 100 {
		q = string([]rune(q)[:100])
	}
	heading := "搜索文章"
	if q != "" {
		heading = "搜索：" + q
	}
	return h.renderList(c, "search", services.ArticleFilter{Query: q}, heading, "在标题、摘要与正文中查找已发布文章。", render.WithQuery("/search", "q", q))
}

// ShowArticle 文章详情页，同时累加浏览量。
func (h *Handler) ShowArticle(c *webman.Context) error {
	ctx := c.Request.Context()
	art, err := h.articles.GetPublishedBySlug(ctx, c.Param("slug"))
	if errors.Is(err, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if err != nil {
		return err
	}
	// 浏览量累加失败不影响页面展示。
	if err := h.articles.IncrementViews(ctx, art.ID); err != nil && h.logger != nil {
		h.logger.Warnf("累加文章浏览量失败 (id=%d): %v", art.ID, err)
	}
	art.Views++

	cats, err := h.categories.List(ctx)
	if err != nil {
		return err
	}
	tags, err := h.tags.List(ctx)
	if err != nil {
		return err
	}
	popular, err := h.articles.List(ctx, services.ArticleFilter{PublishedOnly: true, Page: 1, PerPage: 5, Sort: "popular"})
	if err != nil {
		return err
	}

	desc := art.Excerpt
	if desc == "" {
		desc = art.Body
	}
	keywords := make([]string, 0, len(art.Tags))
	for _, t := range art.Tags {
		keywords = append(keywords, t.Name)
	}
	data := render.Data{
		"PageTitle":       art.Title,
		"MetaDescription": render.Excerpt(desc, 160),
		"MetaKeywords":    strings.Join(keywords, ","),
		"Canonical":       "/article/" + url.PathEscape(art.Slug),
		"Article":         art,
		"Categories":      cats,
		"Tags":            tags,
		"Popular":         popular.Items,
	}
	return h.render.Public(c, http.StatusOK, "article", data)
}

// ShowPage 独立页面（如“关于本站”）。
func (h *Handler) ShowPage(c *webman.Context) error {
	ctx := c.Request.Context()
	page, err := h.pages.GetPublishedBySlug(ctx, c.Param("slug"))
	if errors.Is(err, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if err != nil {
		return err
	}
	data := render.Data{
		"PageTitle":       page.Title,
		"MetaDescription": render.Excerpt(page.Body, 160),
		"Canonical":       "/page/" + url.PathEscape(page.Slug),
		"Page":            page,
	}
	return h.render.Public(c, http.StatusOK, "page", data)
}

// NotFound 渲染站点风格的 404 页面。
func (h *Handler) NotFound(c *webman.Context) error {
	return h.render.Err(c, http.StatusNotFound, "页面不存在", "你访问的页面可能已被移动或删除，可以尝试搜索或返回首页。")
}
