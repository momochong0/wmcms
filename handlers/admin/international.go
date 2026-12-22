package admin

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
	"strings"
)

func (h *Handler) SEO(c *webman.Context) error {
	ctx := c.Request.Context()
	list, e := h.products.SEO(ctx, "", true)
	if e != nil {
		return e
	}
	var m services.LocalSEO
	for _, v := range list {
		if v.Lang == c.Query("lang") && v.Path == c.Query("path") {
			m = v
		}
	}
	if c.Request.Method == "POST" {
		m = services.LocalSEO{Lang: strings.ToLower(strings.TrimSpace(c.Post("lang"))), Path: strings.TrimSpace(c.Post("path")), Title: c.Post("title"), Description: c.Post("description"), Keywords: c.Post("keywords"), Published: c.Post("publish") == "1"}
		e = h.products.SaveSEO(ctx, m, c.Post("action") == "remove")
	}
	return h.extensionPage(c, "seo", "多语言 SEO", render.Data{"Form": m, "Items": list}, e)
}
func (h *Handler) MailCopies(c *webman.Context) error {
	ctx := c.Request.Context()
	list, e := h.inquiries.MailCopies(ctx)
	if e != nil {
		return e
	}
	var m services.MailCopy
	for _, v := range list {
		if v.Kind == c.Query("kind") && v.Lang == c.Query("lang") {
			m = v
		}
	}
	if c.Request.Method == "POST" {
		m = services.MailCopy{Kind: c.Post("kind"), Lang: strings.ToLower(strings.TrimSpace(c.Post("lang"))), Subject: c.Post("subject"), Body: c.Post("body")}
		e = h.inquiries.SaveMailCopy(ctx, m, c.Post("action") == "remove")
	}
	return h.extensionPage(c, "mail_copies", "多语言邮件", render.Data{"Form": m, "Items": list}, e)
}
