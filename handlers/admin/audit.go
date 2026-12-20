package admin

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
)

// AuditIndex 分页展示后台操作审计日志（仅管理员可访问，权限由路由中间件保证）。
func (h *Handler) AuditIndex(c *webman.Context) error {
	if h.audit == nil {
		return webman.NotFound("审计日志不可用")
	}
	ctx := c.Request.Context()
	q := truncate(strings.TrimSpace(c.Query("q")), 100)
	action := strings.TrimSpace(c.Query("action"))
	page := c.QueryInt("page", 1)
	f := services.AuditFilter{Action: action, Query: q, Page: page, PerPage: 20}
	list, err := h.audit.List(ctx, f)
	if err != nil {
		return err
	}
	base := "/admin/audit"
	params := url.Values{}
	if q != "" {
		params.Set("q", q)
	}
	if action != "" {
		params.Set("action", action)
	}
	if enc := params.Encode(); enc != "" {
		base += "?" + enc
	}
	pg := render.Paginate(base, list.Page, list.PerPage, list.Total)
	if pg.Page != list.Page {
		f.Page = pg.Page
		list, err = h.audit.List(ctx, f)
		if err != nil {
			return err
		}
		pg = render.Paginate(base, list.Page, list.PerPage, list.Total)
	}
	return h.render.Admin(c, http.StatusOK, "audit", render.Data{
		"PageTitle":  "操作审计",
		"ActiveNav":  "audit",
		"Logs":       list.Items,
		"Pagination": pg,
		"Filter": map[string]string{
			"Query":  q,
			"Action": action,
		},
	})
}
