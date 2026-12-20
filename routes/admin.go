package routes

import (
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/admin"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

// registerAdmin 注册后台路由。
// 整个 /admin 分组启用 CSRF 校验；除登录/登出外的页面都要求登录，站点设置还要求管理员角色。
func registerAdmin(r *webman.Router, h *admin.Handler, auth *services.Auth) {
	r.Group("/admin", func(g *webman.Group) {
		// 登录与登出（无需登录，但受 CSRF 保护）
		g.GET("/login", h.ShowLogin).Name("admin.login")
		g.POST("/login", h.Login)
		g.POST("/logout", h.Logout)

		// 以下路由要求已登录
		g.Group("", func(p *webman.Group) {
			p.GET("", h.Dashboard).Name("admin.dashboard")

			p.GET("/articles", h.ArticlesIndex).Name("admin.articles")
			p.GET("/articles/create", h.ArticleCreate).Name("admin.articles.create")
			p.POST("/articles", h.ArticleStore)
			p.GET("/articles/{id}/edit", h.ArticleEdit).Name("admin.articles.edit")
			p.POST("/articles/{id}", h.ArticleUpdate)
			p.POST("/articles/{id}/delete", h.ArticleDestroy)

			p.GET("/categories", h.CategoriesIndex).Name("admin.categories")
			p.GET("/categories/create", h.CategoryCreate).Name("admin.categories.create")
			p.POST("/categories", h.CategoryStore)
			p.GET("/categories/{id}/edit", h.CategoryEdit).Name("admin.categories.edit")
			p.POST("/categories/{id}", h.CategoryUpdate)
			p.POST("/categories/{id}/delete", h.CategoryDestroy)

			p.GET("/pages", h.PagesIndex).Name("admin.pages")
			p.GET("/pages/create", h.PageCreate).Name("admin.pages.create")
			p.POST("/pages", h.PageStore)
			p.GET("/pages/{id}/edit", h.PageEdit).Name("admin.pages.edit")
			p.POST("/pages/{id}", h.PageUpdate)
			p.POST("/pages/{id}/delete", h.PageDestroy)

			p.GET("/media", h.MediaIndex).Name("admin.media")
			p.POST("/media", h.MediaUpload)
			p.POST("/media/{id}/delete", h.MediaDestroy)

			p.GET("/profile", h.ProfileIndex).Name("admin.profile")
			p.POST("/profile/password", h.ProfilePassword)
		}, middleware.RequireAuth(auth))

		// 站点设置仅管理员可访问
		g.Group("/settings", func(s *webman.Group) {
			s.GET("", h.SettingsIndex).Name("admin.settings")
			s.POST("", h.SettingsUpdate)
		}, middleware.RequireAuth(auth), middleware.RequireAdmin())
	}, middleware.CSRF())
}
