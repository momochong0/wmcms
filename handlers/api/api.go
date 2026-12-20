// Package api 实现 wmcms 的只读 JSON API（/api/v1）。
// 所有接口只暴露已发布内容；错误响应由 webmango 统一渲染为 {"code":..,"message":..}。
package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/services"
)

// Handler 聚合 API 处理器所需的依赖。
type Handler struct {
	db         *sql.DB
	articles   *services.Articles
	categories *services.Categories
	tags       *services.Tags
	pages      *services.Pages
	settings   *services.Settings
	version    string
}

// New 创建 API 处理器。
func New(db *sql.DB, articles *services.Articles, categories *services.Categories, tags *services.Tags, pages *services.Pages, settings *services.Settings, version string) *Handler {
	return &Handler{
		db:         db,
		articles:   articles,
		categories: categories,
		tags:       tags,
		pages:      pages,
		settings:   settings,
		version:    version,
	}
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func normalizeSort(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "oldest", "popular":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "newest"
	}
}

// Health 健康检查：返回服务版本、时间与数据库连通性。
func (h *Handler) Health(c *webman.Context) error {
	dbState := "ok"
	status := "ok"
	code := http.StatusOK
	if err := h.db.PingContext(c.Request.Context()); err != nil {
		dbState = "error"
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	return c.JSON(code, webman.M{
		"data": webman.M{
			"status":   status,
			"service":  "wmcms",
			"version":  h.version,
			"database": dbState,
			"time":     time.Now().Format(time.RFC3339),
		},
	})
}

// ListArticles 返回已发布文章的分页列表。
// 查询参数：page、per_page（1-50）、category（分类 slug）、tag（标签 slug）、q（关键词）、sort（newest|oldest|popular）。
func (h *Handler) ListArticles(c *webman.Context) error {
	ctx := c.Request.Context()
	page := clamp(c.QueryInt("page", 1), 1, 1_000_000)
	perPage := clamp(c.QueryInt("per_page", 10), 1, 50)
	sort := normalizeSort(c.Query("sort"))
	q := strings.TrimSpace(c.Query("q"))
	if r := []rune(q); len(r) > 100 {
		q = string(r[:100])
	}
	filter := services.ArticleFilter{
		PublishedOnly: true,
		CategorySlug:  strings.TrimSpace(c.Query("category")),
		TagSlug:       strings.TrimSpace(c.Query("tag")),
		Query:         q,
		Page:          page,
		PerPage:       perPage,
		Sort:          sort,
	}
	list, err := h.articles.List(ctx, filter)
	if err != nil {
		return err
	}
	totalPages := 0
	if list.Total > 0 {
		totalPages = (list.Total + perPage - 1) / perPage
	}
	return c.JSON(http.StatusOK, webman.M{
		"data": list.Items,
		"meta": webman.M{
			"page":        list.Page,
			"per_page":    list.PerPage,
			"total":       list.Total,
			"total_pages": totalPages,
			"sort":        sort,
		},
	})
}

// GetArticle 按 slug 返回一篇已发布文章。
func (h *Handler) GetArticle(c *webman.Context) error {
	art, err := h.articles.GetPublishedBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("文章不存在")
	}
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, webman.M{"data": art})
}

// ListCategories 返回全部分类（含文章数量）。
func (h *Handler) ListCategories(c *webman.Context) error {
	cats, err := h.categories.List(c.Request.Context())
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, webman.M{"data": cats})
}

// ListTags 返回全部标签（含文章数量）。
func (h *Handler) ListTags(c *webman.Context) error {
	tags, err := h.tags.List(c.Request.Context())
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, webman.M{"data": tags})
}

// GetPage 按 slug 返回一篇已发布页面。
func (h *Handler) GetPage(c *webman.Context) error {
	page, err := h.pages.GetPublishedBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("页面不存在")
	}
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, webman.M{"data": page})
}

// GetSettings 返回公开的站点设置项。
func (h *Handler) GetSettings(c *webman.Context) error {
	all, err := h.settings.All(c.Request.Context())
	if err != nil {
		return err
	}
	out := make(map[string]string, len(services.SettingKeys))
	for _, k := range services.SettingKeys {
		out[k] = all[k]
	}
	return c.JSON(http.StatusOK, webman.M{"data": out})
}
