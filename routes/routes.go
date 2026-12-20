// Package routes 注册 wmcms 的全部 HTTP 路由：公开站点（web）、只读 API（api）与后台（admin）。
package routes

import (
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/admin"
	"github.com/momochong0/wmcms/handlers/api"
	"github.com/momochong0/wmcms/handlers/site"
	"github.com/momochong0/wmcms/services"
)

// Register 由 webmango 在路由编译前调用（bootstrap.Options 中作为 Routes 传入）。
func Register(r *webman.Router) {
	siteH := webman.MustResolve[*site.Handler]()
	apiH := webman.MustResolve[*api.Handler]()
	adminH := webman.MustResolve[*admin.Handler]()
	authSvc := webman.MustResolve[*services.Auth]()

	registerWeb(r, siteH)
	registerAPI(r, apiH)
	registerAdmin(r, adminH, authSvc)

	// 兜底 404：/api 前缀由框架渲染 JSON，/admin 使用框架错误页，其余路径使用站点风格 404 页面。
	r.Fallback(func(c *webman.Context) error {
		p := c.Path()
		if p == "/api" || strings.HasPrefix(p, "/api/") {
			return webman.NotFound("接口不存在")
		}
		if p == "/admin" || strings.HasPrefix(p, "/admin/") {
			return webman.NotFound("页面不存在")
		}
		return siteH.NotFound(c)
	})
}
