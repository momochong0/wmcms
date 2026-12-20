package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

type pageForm struct {
	Title     string
	Slug      string
	Body      string
	Status    string
	ShowInNav string
	SortOrder string
}

func pageFormFromPost(c *webman.Context) pageForm {
	nav := strings.TrimSpace(c.Post("show_in_nav"))
	if nav == "on" || nav == "true" {
		nav = "1"
	}
	return pageForm{
		Title:     c.Post("title"),
		Slug:      c.Post("slug"),
		Body:      c.Post("body"),
		Status:    strings.TrimSpace(c.Post("status")),
		ShowInNav: nav,
		SortOrder: strings.TrimSpace(c.Post("sort_order")),
	}
}

func pageFormFromPage(p *models.Page) pageForm {
	f := pageForm{
		Title:  p.Title,
		Slug:   p.Slug,
		Body:   p.Body,
		Status: p.Status,
	}
	if p.ShowInNav {
		f.ShowInNav = "1"
	}
	f.SortOrder = strconv.Itoa(p.SortOrder)
	return f
}

func pageInputFromForm(f pageForm) (services.PageInput, services.ValidationErrors) {
	errs := services.ValidationErrors{}
	in := services.PageInput{
		Title:     f.Title,
		Slug:      f.Slug,
		Body:      f.Body,
		Status:    f.Status,
		ShowInNav: f.ShowInNav == "1" || f.ShowInNav == "on" || f.ShowInNav == "true",
	}
	if in.Status == "" {
		in.Status = models.PageStatusDraft
	}
	if f.SortOrder != "" {
		n, err := strconv.Atoi(f.SortOrder)
		if err != nil || n < -100000 || n > 100000 {
			errs.Add("sort_order", "排序值必须是 -100000 到 100000 之间的整数")
		} else {
			in.SortOrder = n
		}
	}
	return in, errs
}

func (h *Handler) renderPageForm(c *webman.Context, status int, editing bool, id int64, form pageForm, errs map[string]string) error {
	if errs == nil {
		errs = map[string]string{}
	}
	title := "新建页面"
	action := "/admin/pages"
	if editing {
		title = "编辑页面"
		action = fmt.Sprintf("/admin/pages/%d", id)
	}
	return h.render.Admin(c, status, "page_form", render.Data{
		"PageTitle": title,
		"ActiveNav": "pages",
		"Editing":   editing,
		"PageID":    id,
		"Form":      form,
		"Errors":    errs,
		"HasErrors": len(errs) > 0,
		"Action":    action,
		"Statuses":  pageStatusOptions(),
	})
}

// PagesIndex 列出全部页面。
func (h *Handler) PagesIndex(c *webman.Context) error {
	pages, err := h.pages.List(c.Request.Context())
	if err != nil {
		return err
	}
	return h.render.Admin(c, http.StatusOK, "pages", render.Data{
		"PageTitle": "页面管理",
		"ActiveNav": "pages",
		"Pages":     pages,
	})
}

// PageCreate 显示新建页面表单。
func (h *Handler) PageCreate(c *webman.Context) error {
	return h.renderPageForm(c, http.StatusOK, false, 0, pageForm{Status: models.PageStatusDraft, SortOrder: "0"}, nil)
}

// PageStore 保存新页面。
func (h *Handler) PageStore(c *webman.Context) error {
	ctx := c.Request.Context()
	form := pageFormFromPost(c)
	in, errs := pageInputFromForm(form)
	if errs.HasErrors() {
		return h.renderPageForm(c, http.StatusUnprocessableEntity, false, 0, form, fieldErrors(errs))
	}
	page, err := h.pages.Create(ctx, in)
	if err != nil {
		if verrs, ok := validationErrors(err); ok {
			return h.renderPageForm(c, http.StatusUnprocessableEntity, false, 0, form, fieldErrors(mergeErrors(errs, verrs)))
		}
		return err
	}
	subjectID := page.ID
	h.recordAudit(c, h.currentUser(c), "page.create", "创建页面「"+page.Title+"」", "page", &subjectID)
	h.logInfo("后台创建页面 #%d「%s」", page.ID, page.Title)
	return h.flash(c, "/admin/pages", middleware.FlashSuccess, fmt.Sprintf("页面「%s」已创建", page.Title))
}

// PageEdit 显示编辑页面表单。
func (h *Handler) PageEdit(c *webman.Context) error {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("页面不存在")
	}
	page, err := h.pages.GetByID(c.Request.Context(), id)
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("页面不存在")
	}
	if err != nil {
		return err
	}
	return h.renderPageForm(c, http.StatusOK, true, page.ID, pageFormFromPage(page), nil)
}

// PageUpdate 更新页面。
func (h *Handler) PageUpdate(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("页面不存在")
	}
	if _, err := h.pages.GetByID(ctx, id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("页面不存在")
		}
		return err
	}
	form := pageFormFromPost(c)
	in, errs := pageInputFromForm(form)
	if errs.HasErrors() {
		return h.renderPageForm(c, http.StatusUnprocessableEntity, true, id, form, fieldErrors(errs))
	}
	page, err := h.pages.Update(ctx, id, in)
	if err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("页面不存在")
		}
		if verrs, ok := validationErrors(err); ok {
			return h.renderPageForm(c, http.StatusUnprocessableEntity, true, id, form, fieldErrors(mergeErrors(errs, verrs)))
		}
		return err
	}
	subjectID := page.ID
	h.recordAudit(c, h.currentUser(c), "page.update", "更新页面「"+page.Title+"」", "page", &subjectID)
	h.logInfo("后台更新页面 #%d「%s」", page.ID, page.Title)
	return h.flash(c, fmt.Sprintf("/admin/pages/%d/edit", id), middleware.FlashSuccess, "页面已更新")
}

// PageDestroy 删除页面。
func (h *Handler) PageDestroy(c *webman.Context) error {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("页面不存在")
	}
	err := h.pages.Delete(c.Request.Context(), id)
	if errors.Is(err, services.ErrNotFound) {
		return h.flash(c, "/admin/pages", middleware.FlashError, "页面不存在或已被删除")
	}
	if err != nil {
		return err
	}
	subjectID := id
	h.recordAudit(c, h.currentUser(c), "page.delete", "删除页面 #"+itoa(id), "page", &subjectID)
	h.logInfo("后台删除页面 #%d", id)
	return h.flash(c, "/admin/pages", middleware.FlashSuccess, "页面已删除")
}
