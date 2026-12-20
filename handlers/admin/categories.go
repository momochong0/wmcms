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

type categoryForm struct {
	Name        string
	Slug        string
	Description string
	SortOrder   string
}

func categoryFormFromPost(c *webman.Context) categoryForm {
	return categoryForm{
		Name:        c.Post("name"),
		Slug:        c.Post("slug"),
		Description: c.Post("description"),
		SortOrder:   strings.TrimSpace(c.Post("sort_order")),
	}
}

func categoryFormFromCategory(cat *models.Category) categoryForm {
	return categoryForm{
		Name:        cat.Name,
		Slug:        cat.Slug,
		Description: cat.Description,
		SortOrder:   strconv.Itoa(cat.SortOrder),
	}
}

func categoryInputFromForm(f categoryForm) (services.CategoryInput, services.ValidationErrors) {
	errs := services.ValidationErrors{}
	in := services.CategoryInput{Name: f.Name, Slug: f.Slug, Description: f.Description}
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

func (h *Handler) renderCategoryForm(c *webman.Context, status int, editing bool, id int64, form categoryForm, errs map[string]string) error {
	if errs == nil {
		errs = map[string]string{}
	}
	title := "新建分类"
	action := "/admin/categories"
	if editing {
		title = "编辑分类"
		action = fmt.Sprintf("/admin/categories/%d", id)
	}
	return h.render.Admin(c, status, "category_form", render.Data{
		"PageTitle":  title,
		"ActiveNav":  "categories",
		"Editing":    editing,
		"CategoryID": id,
		"Form":       form,
		"Errors":     errs,
		"HasErrors":  len(errs) > 0,
		"Action":     action,
	})
}

// CategoriesIndex 列出全部分类。
func (h *Handler) CategoriesIndex(c *webman.Context) error {
	cats, err := h.categories.List(c.Request.Context())
	if err != nil {
		return err
	}
	return h.render.Admin(c, http.StatusOK, "categories", render.Data{
		"PageTitle":  "分类管理",
		"ActiveNav":  "categories",
		"Categories": cats,
	})
}

// CategoryCreate 显示新建分类表单。
func (h *Handler) CategoryCreate(c *webman.Context) error {
	return h.renderCategoryForm(c, http.StatusOK, false, 0, categoryForm{SortOrder: "0"}, nil)
}

// CategoryStore 保存新分类。
func (h *Handler) CategoryStore(c *webman.Context) error {
	ctx := c.Request.Context()
	form := categoryFormFromPost(c)
	in, errs := categoryInputFromForm(form)
	if errs.HasErrors() {
		return h.renderCategoryForm(c, http.StatusUnprocessableEntity, false, 0, form, fieldErrors(errs))
	}
	cat, err := h.categories.Create(ctx, in)
	if err != nil {
		if verrs, ok := validationErrors(err); ok {
			return h.renderCategoryForm(c, http.StatusUnprocessableEntity, false, 0, form, fieldErrors(mergeErrors(errs, verrs)))
		}
		return err
	}
	subjectID := cat.ID
	h.recordAudit(c, h.currentUser(c), "category.create", "创建分类「"+cat.Name+"」", "category", &subjectID)
	h.logInfo("后台创建分类 #%d「%s」", cat.ID, cat.Name)
	return h.flash(c, "/admin/categories", middleware.FlashSuccess, fmt.Sprintf("分类「%s」已创建", cat.Name))
}

// CategoryEdit 显示编辑分类表单。
func (h *Handler) CategoryEdit(c *webman.Context) error {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("分类不存在")
	}
	cat, err := h.categories.GetByID(c.Request.Context(), id)
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("分类不存在")
	}
	if err != nil {
		return err
	}
	return h.renderCategoryForm(c, http.StatusOK, true, cat.ID, categoryFormFromCategory(cat), nil)
}

// CategoryUpdate 更新分类。
func (h *Handler) CategoryUpdate(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("分类不存在")
	}
	if _, err := h.categories.GetByID(ctx, id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("分类不存在")
		}
		return err
	}
	form := categoryFormFromPost(c)
	in, errs := categoryInputFromForm(form)
	if errs.HasErrors() {
		return h.renderCategoryForm(c, http.StatusUnprocessableEntity, true, id, form, fieldErrors(errs))
	}
	cat, err := h.categories.Update(ctx, id, in)
	if err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("分类不存在")
		}
		if verrs, ok := validationErrors(err); ok {
			return h.renderCategoryForm(c, http.StatusUnprocessableEntity, true, id, form, fieldErrors(mergeErrors(errs, verrs)))
		}
		return err
	}
	subjectID := cat.ID
	h.recordAudit(c, h.currentUser(c), "category.update", "更新分类「"+cat.Name+"」", "category", &subjectID)
	h.logInfo("后台更新分类 #%d「%s」", cat.ID, cat.Name)
	return h.flash(c, "/admin/categories", middleware.FlashSuccess, "分类已更新")
}

// CategoryDestroy 删除分类（其下文章的分类会被置空）。
func (h *Handler) CategoryDestroy(c *webman.Context) error {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("分类不存在")
	}
	err := h.categories.Delete(c.Request.Context(), id)
	if errors.Is(err, services.ErrNotFound) {
		return h.flash(c, "/admin/categories", middleware.FlashError, "分类不存在或已被删除")
	}
	if err != nil {
		return err
	}
	subjectID := id
	h.recordAudit(c, h.currentUser(c), "category.delete", "删除分类 #"+itoa(id), "category", &subjectID)
	h.logInfo("后台删除分类 #%d", id)
	return h.flash(c, "/admin/categories", middleware.FlashSuccess, "分类已删除")
}
