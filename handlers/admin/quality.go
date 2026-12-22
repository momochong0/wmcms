package admin

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/plugins"
)

func (h *Handler) Quality(c *webman.Context) error {
	list, e := h.products.ReviewProducts(c.Request.Context())
	if e != nil {
		return e
	}
	statuses, e := h.products.ReviewStatus(c.Request.Context())
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		e = h.products.ReviewTranslation(c.Request.Context(), formID(c.Post("id")), formID(c.Post("revision")), h.currentUser(c).Name)
	}
	all := plugins.Review(list)
	rows := make([]plugins.Finding, 0, len(all))
	for _, item := range all {
		if c.Query("missing") == "1" && item.Percent == 100 {
			continue
		}
		rows = append(rows, item)
	}
	return h.extensionPage(c, "quality", "产品 SEO 与翻译检查", render.Data{"Items": rows, "Statuses": statuses}, e)
}
