package site

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
	"strconv"
)

func (h *Handler) Video(c *webman.Context) error {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	name, e := webman.MustResolve[*services.Videos]().Find(c.Request.Context(), id)
	if errors.Is(e, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if e != nil {
		return e
	}
	c.WithHeader("Cache-Control", "no-cache")
	return c.File(name)
}
func (h *Handler) Store(c *webman.Context) error {
	slug := c.Param("page")
	if slug == "" {
		slug = "home"
	}
	f, l, e := h.products.StorePage(c.Request.Context(), c.Param("store"), slug)
	if errors.Is(e, services.ErrNotFound) {
		return h.NotFound(c)
	}
	if e != nil {
		return e
	}
	return h.render.Public(c, 200, "store", render.Data{"Canonical": "/s/" + f.Slug + "/" + slug, "PageTitle": l.Title, "Store": f, "Layout": l, "Locale": f.Lang, "English": f.Lang != "zh"})
}
