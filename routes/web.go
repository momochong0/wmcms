package routes

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/plugins"

	"github.com/momochong0/wmcms/handlers/site"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/realtime"
)

// registerWeb 注册公开站点路由（询价写操作单独校验 CSRF）。
func registerWeb(r *webman.Router, h *site.Handler, rt *realtime.Handler, auth middleware.AuthDeps) {
	r.GET("/videos/{id}", plugins.Gate("videos", h.Video))
	r.GET("/s/{store}", plugins.Gate("studio", h.Store))
	r.GET("/s/{store}/{page}", plugins.Gate("studio", h.Store))
	r.GET("/", h.Home).Name("home")
	// 公开 WS：匿名可订阅 public；已登录用户可凭会话订阅 user:<本人ID>。
	r.Group("", func(g *webman.Group) {
		g.GET("/ws", rt.WS).Name("realtime.ws")
	}, auth.OptionalAuth)
	for _, prefix := range []string{"", "/en"} {
		r.GET(prefix+"/compare", h.Compare)
		r.Group(prefix+"/contact", func(g *webman.Group) { g.GET("", h.Contact); g.POST("", h.Contact) }, middleware.CSRF())
		r.GET(prefix+"/downloads", plugins.Gate("documents", h.Downloads))
		r.GET(prefix+"/downloads/{id}", plugins.Gate("documents", h.Download))

		r.GET(prefix+"/info/{kind}/{slug}", plugins.Gate("content", h.Block))

	}
	r.GET("/intl/{lang}/info/{kind}/{slug}", plugins.Gate("content", h.Block))
	r.GET("/en", plugins.Gate("content", h.EnglishHome))
	r.GET("/en/articles", plugins.Gate("content", h.EnglishHome))
	r.GET("/en/search", plugins.Gate("content", h.EnglishHome))

	r.GET("/en/products", h.ProductsIndex)
	r.GET("/en/products/{id}", h.ShowProduct)
	r.Group("/en/inquiry", func(g *webman.Group) {
		g.GET("", h.Basket)
		g.POST("/basket", h.ChangeBasket)
		g.POST("", h.SubmitInquiry)
	}, middleware.CSRF())
	r.GET("/products", h.ProductsIndex).Name("products")
	r.GET("/products/{id}", h.ShowProduct).Name("product")
	r.Group("/inquiry", func(g *webman.Group) {
		g.GET("", h.Basket).Name("inquiry")
		g.POST("/basket", h.ChangeBasket)
		g.POST("", h.SubmitInquiry)
	}, middleware.CSRF())
	r.GET("/articles", h.ListAll).Name("articles")
	r.GET("/search", h.Search).Name("search")
	r.GET("/category/{slug}", h.Category).Name("category")
	r.GET("/tag/{slug}", h.Tag).Name("tag")
	r.GET("/article/{slug}", h.ShowArticle).Name("article")
	r.GET("/page/{slug}", h.ShowPage).Name("page")
	r.GET("/feed.xml", h.Feed).Name("feed")
	r.GET("/sitemap.xml", h.Sitemap).Name("sitemap")
	r.GET("/robots.txt", h.Robots).Name("robots")
	r.GET("/media/{filename}", h.MediaFile).Name("media")
}
