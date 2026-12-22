package admin

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) CopyProduct(c *webman.Context) error {
	id, _ := parseID(c.Param("id"))
	sku := c.Post("sku")
	newID, e := h.products.CopyDraft(c.Request.Context(), id, sku)
	if errors.Is(e, services.ErrNotFound) {
		return webman.NotFound("产品不存在")
	}
	if v, ok := validationErrors(e); ok {
		return h.render.Admin(c, 422, "copy", render.Data{"PageTitle": "复制产品", "SKU": sku, "Errors": fieldErrors(v)})
	}
	if e != nil {
		return e
	}
	h.recordAudit(c, nil, "product.copy", "复制产品为草稿", "product", &newID)
	return h.flash(c, "/admin/products/"+itoa(newID)+"/edit", middleware.FlashSuccess, "已复制到草稿，请重新填写独立规格及短地址")
}
