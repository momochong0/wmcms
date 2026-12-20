package routes

import (
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/site"
)

// registerWeb 注册公开站点路由（全部为 GET，便于缓存与订阅）。
func registerWeb(r *webman.Router, h *site.Handler) {
	r.GET("/", h.Home).Name("home")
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
