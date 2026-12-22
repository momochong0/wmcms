package routes

import (
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/admin"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/realtime"
)

// registerAdmin 注册后台路由。
// 整个 /admin 分组启用 CSRF 校验；除登录/登出外的页面都要求登录，站点设置还要求管理员角色。
func registerAdmin(r *webman.Router, h *admin.Handler, auth middleware.AuthDeps, rt *realtime.Handler) {
	authMW := auth.RequireAuth
	r.Group("/admin", func(g *webman.Group) {
		// 登录与登出（无需登录，但受 CSRF 保护）
		g.GET("/login", h.ShowLogin).Name("admin.login")
		g.POST("/login", h.Login)
		g.POST("/logout", h.Logout)

		// 以下路由要求已登录
		g.Group("", func(p *webman.Group) {
			p.GET("", h.Dashboard).Name("admin.dashboard")

		}, authMW)
		g.Group("", func(p *webman.Group) {
			p.GET("/catalog", h.Catalog)
			p.POST("/catalog", h.Catalog)
			p.GET("/products", h.ProductsIndex).Name("admin.products")
			p.GET("/products/create", h.ProductForm)
			p.GET("/products/{id}/edit", h.ProductForm)
			p.POST("/products", h.ProductSave)
			p.POST("/products/{id}", h.ProductSave)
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

			// 回收站（软删除文章）
			p.GET("/articles/trash", h.ArticlesTrash).Name("admin.articles.trash")
			p.POST("/articles/{id}/restore", h.ArticleRestore)
			p.POST("/articles/{id}/force-delete", h.ArticleForceDelete)

		}, authMW, middleware.RequireRoles(models.RoleAdmin, models.RoleEditor))
		g.Group("", func(p *webman.Group) {
			// 站内通知中心
			p.GET("/notifications", h.NotificationsIndex).Name("admin.notifications")
			p.POST("/notifications/read-all", h.NotificationsReadAll)
			p.POST("/notifications/{id}/read", h.NotificationRead)
			p.POST("/notifications/{id}/delete", h.NotificationDelete)

			// 登录会话与设备管理
			p.GET("/sessions", h.SessionsIndex).Name("admin.sessions")
			p.POST("/sessions/{id}/revoke", h.SessionRevoke)

			// 实时 WebSocket（后台频道：admin 或 user:<当前用户ID>）
			p.GET("/ws", rt.WS).Name("admin.ws")

			p.GET("/profile", h.ProfileIndex).Name("admin.profile")
			p.POST("/profile/password", h.ProfilePassword)
		}, authMW)

		// 询盘含客户联系方式，仅管理员可访问。
		g.Group("/customers", func(a *webman.Group) { a.GET("", h.Customers); a.POST("", h.Customers) }, authMW, middleware.RequireAdmin())
		g.Group("/inquiries", func(a *webman.Group) {
			a.GET("", h.InquiriesIndex).Name("admin.inquiries")
			a.GET("/{id}", h.InquiryDetail)
			a.POST("/{id}/follow", h.InquiryFollow)
			a.POST("/{id}/status", h.InquiryStatus)
		}, authMW, middleware.RequireRoles(models.RoleAdmin, models.RoleSales))
		g.Group("/inquiries", func(a *webman.Group) {
			a.POST("/{id}/retry", h.InquiryRetry)
		}, authMW, middleware.RequireAdmin())
		// 操作审计日志（仅管理员）
		g.Group("/audit", func(a *webman.Group) {
			a.GET("", h.AuditIndex).Name("admin.audit")
		}, authMW, middleware.RequireAdmin())

		// 站点设置仅管理员可访问
		g.Group("/settings", func(s *webman.Group) {
			s.GET("", h.SettingsIndex).Name("admin.settings")
			s.POST("", h.SettingsUpdate)
		}, authMW, middleware.RequireAdmin())
	}, middleware.CSRF())
}
