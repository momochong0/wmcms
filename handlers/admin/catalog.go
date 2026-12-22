package admin

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
	"strconv"
)

func formID(s string) int64 {
	if s == "" || s == "0" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return -1
	}
	return n
}
func (h *Handler) Catalog(c *webman.Context) error {
	ctx := c.Request.Context()
	entries, err := h.products.Catalog(ctx)
	if err != nil {
		return err
	}
	data := render.Data{"PageTitle": "分类、品牌及参数模板", "ActiveNav": "products", "Catalog": entries}
	var f models.CatalogEntry
	status := 200
	if c.Request.Method == "POST" {
		f = models.CatalogEntry{ID: formID(c.Post("id")), Parent: formID(c.Post("parent")), Kind: c.Post("kind"), Name: c.Post("name"), English: c.Post("english"), Fields: c.Post("fields")}
		id := f.ID
		msg := "目录项已保存"
		if c.Post("action") == "delete" {
			err = h.products.DeleteEntry(ctx, id)
			msg = "目录项已删除"
		} else {
			id, err = h.products.SaveEntry(ctx, f)
		}
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("目录项不存在")
		}
		if err == nil {
			h.recordAudit(c, nil, "catalog.change", msg, "catalog", &id)
			return h.flash(c, "/admin/catalog", middleware.FlashSuccess, msg)
		}
		errs, ok := validationErrors(err)
		if !ok {
			return err
		}
		data["Errors"] = fieldErrors(errs)
		status = 422
	} else if raw := c.Query("edit"); raw != "" {
		for _, e := range entries {
			if e.ID == formID(raw) {
				f = e
				break
			}
		}
		if f.ID == 0 {
			return webman.NotFound("目录项不存在")
		}
	}
	data["Form"] = f
	return h.render.Admin(c, status, "catalog", data)
}
