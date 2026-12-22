package routes

import (
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/site"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/realtime"
)

// registerWeb 注册公开站点路由（询价写操作单独校验 CSRF）。
func registerWeb(r *webman.Router, h *site.Handler, rt *realtime.Handler, auth middleware.AuthDeps) {
	r.GET("/", h.Home).Name("home")
	// 公开 WS：匿名可订阅 public；已登录用户可凭会话订阅 user:<本人ID>。
	r.Group("", func(g *webman.Group) {
		g.GET("/ws", rt.WS).Name("realtime.ws")
	}, auth.OptionalAuth)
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
