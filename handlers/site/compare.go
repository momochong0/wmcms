package site

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
	"strconv"
)

func (h *Handler) Compare(c *webman.Context) error {
	var ids []int64
	for _, raw := range c.Request.URL.Query()["id"] {
		id, _ := strconv.ParseInt(raw, 10, 64)
		ids = append(ids, id)
	}
	en := tradePrefix(c) != ""
	rows, e := h.products.Compare(c.Request.Context(), ids, en)
	if errors.Is(e, services.ErrNotFound) {
		return h.NotFound(c)
	}
	status := 200
	var v services.ValidationErrors
	if e != nil {
		if !errors.As(e, &v) {
			return e
		}
		status = 422
	}
	title := "产品比较"
	if en {
		title = "Compare products"
	}
	return h.render.Public(c, status, "compare", render.Data{"English": en, "Prefix": tradePrefix(c), "NoIndex": true, "PageTitle": title, "Rows": rows, "Errors": v})
}
