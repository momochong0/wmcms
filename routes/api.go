package routes

import (
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/api"
	"github.com/momochong0/wmcms/realtime"
)

// registerAPI 注册只读 JSON API（v1 版本前缀）。
func registerAPI(r *webman.Router, h *api.Handler, rt *realtime.Handler) {
	// SSE 实时流（公开频道，供站点页面订阅更新）
	r.GET("/api/v1/stream", rt.Stream).Name("api.stream")
	r.Group("/api/v1", func(g *webman.Group) {
		g.GET("/health", h.Health).Name("api.health")
		g.GET("/articles", h.ListArticles).Name("api.articles")
		g.GET("/articles/{slug}", h.GetArticle).Name("api.article")
		g.GET("/categories", h.ListCategories).Name("api.categories")
		g.GET("/tags", h.ListTags).Name("api.tags")
		g.GET("/pages/{slug}", h.GetPage).Name("api.page")
		g.GET("/settings", h.GetSettings).Name("api.settings")
	})
}
