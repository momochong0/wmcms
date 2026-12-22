package admin

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
	"net/url"
)

func (h *Handler) InquiryFollow(c *webman.Context) error { return h.inquiryAction(c, "follow") }
func (h *Handler) Customers(c *webman.Context) error {
	ctx := c.Request.Context()
	q := truncate(c.Query("q"), 100)
	page := c.QueryInt("page", 1)
	status := 200
	data := render.Data{"PageTitle": "客户与渠道", "ActiveNav": "inquiries", "Query": q}
	if c.Request.Method == "POST" {
		id := formID(c.Post("id"))
		note := c.Post("note")
		err := h.inquiries.CustomerNote(ctx, id, note)
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("客户不存在")
		}
		if err == nil {
			h.recordAudit(c, nil, "customer.note", "修改客户备注", "inquiry", &id)
			return h.flash(c, "/admin/customers", middleware.FlashSuccess, "客户备注已保存")
		}
		if errs, ok := validationErrors(err); ok {
			status = 422
			data["Errors"] = fieldErrors(errs)
			data["Input"] = note
		} else {
			return err
		}
	}
	list, total, err := h.inquiries.Customers(ctx, q, page)
	if err != nil {
		return err
	}
	channels, err := h.inquiries.Channels(ctx)
	if err != nil {
		return err
	}
	data["Customers"] = list
	data["Channels"] = channels
	data["Pagination"] = render.Paginate("/admin/customers?q="+url.QueryEscape(q), page, 20, total)
	return h.render.Admin(c, status, "customers", data)
}
