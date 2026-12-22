package site

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
	"strconv"
	"strings"
)

func (h *Handler) Downloads(c *webman.Context) error {
	list, e := h.products.Documents(c.Request.Context(), true, 0)
	if e != nil {
		return e
	}
	return h.render.Public(c, 200, "downloads", render.Data{"PageTitle": "PDF", "Documents": list, "Prefix": tradePrefix(c), "English": tradePrefix(c) != ""})
}
func (h *Handler) Download(c *webman.Context) error {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	b, e := h.products.Download(c.Request.Context(), id)
	if errors.Is(e, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if e != nil {
		return e
	}
	c.WithHeader("Content-Disposition", "attachment; filename=document-"+strconv.FormatInt(id, 10)+".pdf")
	return c.Blob(200, "application/pdf", b)
}
func (h *Handler) Block(c *webman.Context) error {
	rememberSource(c)
	lang := "zh"
	if tradePrefix(c) != "" {
		lang = "en"
	}
	if locale := c.Param("lang"); locale != "" {
		if locale == "zh" || locale == "en" {
			return h.NotFound(c)
		}
		lang = locale
	}
	list, e := h.products.Blocks(c.Request.Context(), lang, c.Param("kind"), c.Param("slug"), "")
	if e != nil {
		return e
	}
	if len(list) == 0 {
		return h.NotFound(c)
	}
	b := list[0]
	altLang := "en"
	if lang == "en" {
		altLang = "zh"
	}
	other, e := h.products.Blocks(c.Request.Context(), altLang, b.Kind, b.Slug, "")
	if e != nil {
		return e
	}
	var zh, en, alt string
	if len(other) > 0 && (lang == "en" || lang == "zh") {
		zh = h.origin(c) + "/info/" + b.Kind + "/" + b.Slug
		en = h.origin(c) + "/en/info/" + b.Kind + "/" + b.Slug
		alt = other[0].PublicURL()
	}
	return h.render.Public(c, 200, "block", render.Data{"Sections": strings.Split(strings.ReplaceAll(b.Body, "\r\n", "\n"), "\n---\n"), "Locale": b.Lang, "PageTitle": b.Title, "MetaDescription": render.Excerpt(b.Body, 160), "Block": b, "AlternateEN": en, "AlternateZH": zh, "OtherLanguage": alt, "Canonical": h.origin(c) + c.Path(), "Prefix": map[bool]string{true: "/en"}[lang != "zh"], "English": lang != "zh"})
}
func (h *Handler) EnglishHome(c *webman.Context) error {
	rememberSource(c)
	kind := ""
	if c.Path() == "/en/articles" {
		kind = "article"
	}
	list, e := h.products.Blocks(c.Request.Context(), "en", kind, "", c.Query("q"))
	if e != nil {
		return e
	}
	return h.render.Public(c, 200, "english", render.Data{"PageTitle": "Explore", "Blocks": list, "Query": c.Query("q"), "English": true, "Prefix": "/en"})
}
