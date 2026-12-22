package admin

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) Studio(c *webman.Context) error {
	ctx := c.Request.Context()
	f, e := h.products.PrimaryStore(ctx)
	if e != nil {
		return e
	}
	id := f.ID
	if c.Query("site") != "" && formID(c.Query("site")) != id {
		return webman.NotFound("单租户模式仅支持主站")
	}
	pages, e := h.products.Layouts(ctx, id)
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" && c.Post("site") != "" && formID(c.Post("site")) != id {
		return webman.NotFound("站点不存在")
	}
	l := services.Layout{SiteID: id, Slug: "home", Body: "[]"}
	for _, p := range pages {
		if p.Slug == c.Query("edit") {
			l = p
		}
	}
	if c.Request.Method == "POST" {
		publish := c.Post("publish") == "1"
		if c.Post("action") == "site" {
			f = services.Storefront{ID: id, Title: c.Post("title"), Slug: c.Post("slug"), Lang: c.Post("lang"), Published: publish}
			e = h.products.SaveStore(ctx, f)
			if e != nil && id > 0 {
				current, _ := h.products.PrimaryStore(ctx)
				f.Slug = current.Slug
			}
		} else {
			l = services.Layout{SiteID: id, Title: c.Post("title"), Slug: c.Post("slug"), Body: c.Post("body"), Published: publish}
			e = h.products.SaveLayout(ctx, l)
		}
		if e == nil {
			h.recordAudit(c, nil, "studio.save", "保存站点或页面", "site", &id)
			return h.flash(c, c.Request.URL.RequestURI(), middleware.FlashSuccess, "保存成功")
		}
	}
	return h.extensionPage(c, "studio", "主站页面设计", render.Data{"Store": f, "Layout": l, "Layouts": pages}, e)
}
