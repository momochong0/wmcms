package admin

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
)

func (h *Handler) Versions(c *webman.Context) error {
	id := formID(c.Param("id"))
	ctx := c.Request.Context()
	var err error
	if c.Request.Method == "POST" {
		action := c.Post("action")
		err = h.products.RestoreVersion(ctx, id, action, formID(c.Post("revision")))
		if err == nil {
			h.recordAudit(c, nil, "product."+action, "产品版本操作 #"+itoa(id), "product", &id)
			return h.flash(c, "/admin/products", middleware.FlashSuccess, "产品状态已更新，恢复的产品需要重新发布")
		}
	}
	items, e := h.products.Versions(ctx, id)
	if e != nil {
		return e
	}
	return h.extensionPage(c, "versions", "产品历史与回收站", render.Data{"ProductID": id, "Items": items}, err)
}
