package admin

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) Draft(c *webman.Context) error {
	d := render.Data{"PageTitle": "翻译与 SEO 草稿", "Source": c.Post("source"), "Lang": c.Post("lang"), "Mode": c.Post("mode")}
	status := 200
	if c.Request.Method == "POST" {
		v, e := webman.MustResolve[*plugins.Integrations]().Draft(c.Request.Context(), c.Post("source"), c.Post("lang"), c.Post("mode"))
		if e != nil {
			status = 422
			d["Error"] = e.Error()
		} else {
			d["Draft"] = v
			h.recordAudit(c, nil, "assistant.draft", "生成运营草稿", "content", nil)
		}
	}
	return h.render.Admin(c, status, "draft", d)
}
func (h *Handler) Transfer(c *webman.Context) error {
	id := formID(c.Param("id"))
	ctx := c.Request.Context()
	i, e := h.inquiries.Get(ctx, id)
	if errors.Is(e, services.ErrNotFound) {
		return webman.NotFound("询盘不存在")
	}
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		if i.Status == "spam" {
			e = services.ValidationErrors{"transfer": "垃圾询盘不能发送"}
		} else if err := webman.MustResolve[*plugins.Integrations]().Send(ctx, i, c.Post("target")); err != nil {
			e = services.ValidationErrors{"transfer": err.Error()}
		} else {
			h.recordAudit(c, nil, "transfer."+c.Post("target"), "人工推送询盘", "inquiry", &id)
		}
	}
	return h.extensionPage(c, "transfer", "推送询盘", render.Data{"Inquiry": i}, e)
}
