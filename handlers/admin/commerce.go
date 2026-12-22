package admin

import (
	"database/sql"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) ERP(c *webman.Context) error {
	s := webman.MustResolve[*plugins.Integrations]()
	ctx := c.Request.Context()
	db := webman.MustResolve[*sql.DB]()
	v, e := s.Snapshot(ctx, db)
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		if err := s.Sync(ctx, db, c.Post("action"), c.Post("data")); err != nil {
			e = services.ValidationErrors{"sync": "同步未完成，请检查接口和数据。"}
			if c.Post("action") == "save" {
				e = services.ValidationErrors{"sync": "保存失败，请检查订单、时间戳及 SKU"}
			}
		}
	}
	return h.extensionPage(c, "erp", "ERP 订单与库存", render.Data{"Exchange": v, "Data": c.Post("data")}, e)
}
func (h *Handler) Locales(c *webman.Context) error {
	ctx := c.Request.Context()
	items, e := h.products.Languages(ctx)
	if e != nil {
		return e
	}
	lang := c.Query("lang")
	dict, e := h.products.Words(ctx, lang)
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		lang = c.Post("lang")
		e = h.products.Word(ctx, lang, c.Post("source"), c.Post("target"))
	}
	return h.extensionPage(c, "locales", "多语言词典", render.Data{"Items": items, "Dict": dict, "Lang": lang, "Source": c.Post("source"), "Target": c.Post("target")}, e)
}
