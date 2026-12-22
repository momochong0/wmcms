package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) ProductsIndex(c *webman.Context) error {
	page := c.QueryInt("page", 1)
	missing := c.Query("translation") == "missing"
	base := "/admin/products"
	if missing {
		base += "?translation=missing"
	}
	list, total, err := h.products.Search(c.Request.Context(), false, page, services.ProductFilter{MissingEnglish: missing})
	if err != nil {
		return err
	}
	return h.render.Admin(c, 200, "products", render.Data{"PageTitle": "产品管理", "ActiveNav": "products", "Products": list, "MissingEnglish": missing, "Pagination": render.Paginate(base, page, 12, total)})
}

func (h *Handler) ProductForm(c *webman.Context) error {
	p := models.Product{MOQ: 1, Units: "件", Status: "draft"}
	if raw := c.Param("id"); raw != "" {
		id, ok := parseID(raw)
		if !ok {
			return webman.NotFound("产品不存在")
		}
		var err error
		p, err = h.products.Get(c.Request.Context(), id, false)
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("产品不存在")
		}
		if err != nil {
			return err
		}
	}
	return h.renderProduct(c, p, strconv.Itoa(p.MOQ), nil)
}

func (h *Handler) renderProduct(c *webman.Context, p models.Product, moq string, errs services.ValidationErrors) error {
	status := http.StatusOK
	if errs.HasErrors() {
		status = http.StatusUnprocessableEntity
	}
	title, action := "新建产品", "/admin/products"
	if p.ID != 0 {
		title = "编辑产品"
		action += "/" + itoa(p.ID)
	}
	entries, err := h.products.Catalog(c.Request.Context())
	if err != nil {
		return err
	}
	media, err := h.media.List(c.Request.Context())
	if err != nil {
		return err
	}
	return h.render.Admin(c, status, "product_form", render.Data{"Catalog": entries, "Media": media, "PageTitle": title, "ActiveNav": "products", "Action": action, "Form": p, "MOQ": moq, "Errors": fieldErrors(errs)})
}

func (h *Handler) ProductSave(c *webman.Context) error {
	moq, _ := strconv.Atoi(c.Post("moq"))
	p := models.Product{CatalogData: models.CatalogData{CategoryID: formID(c.Post("category_id")), BrandID: formID(c.Post("brand_id")), TemplateID: formID(c.Post("template_id")), Gallery: c.Post("gallery"), Parameters: c.Post("parameters"), EnglishName: c.Post("en_name"), EnglishDescription: c.Post("en_description"), EnglishOrigin: c.Post("en_origin"), EnglishTerms: c.Post("en_terms"), EnglishLead: c.Post("en_lead")}, Name: c.Post("name"), Model: c.Post("model"), SKU: c.Post("sku"), MOQ: moq, Units: c.Post("units"), Specs: c.Post("specs"), LeadTime: c.Post("lead_time"), Terms: c.Post("terms"), Origin: c.Post("origin"), Description: c.Post("description"), Status: c.Post("status")}
	if raw := c.Param("id"); raw != "" {
		var ok bool
		p.ID, ok = parseID(raw)
		if !ok {
			return webman.NotFound("产品不存在")
		}
	}
	id, err := h.products.Save(c.Request.Context(), p)
	if errs, ok := validationErrors(err); ok {
		return h.renderProduct(c, p, c.Post("moq"), errs)
	}
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("产品不存在")
	}
	if err != nil {
		return err
	}
	h.recordAudit(c, nil, "product.save", "保存产品 "+p.SKU, "product", &id)
	return h.flash(c, "/admin/products", middleware.FlashSuccess, "产品已保存")
}

func (h *Handler) InquiriesIndex(c *webman.Context) error {
	page := c.QueryInt("page", 1)
	unsent := c.Query("unsent") == "1"
	base := "/admin/inquiries"
	if unsent {
		base += "?unsent=1"
	}
	scope := int64(0)
	if !h.currentUser(c).IsAdmin() {
		scope = h.currentUser(c).ID
	}
	list, total, err := h.inquiries.ListAssigned(c.Request.Context(), page, unsent, scope)
	if err != nil {
		return err
	}
	return h.render.Admin(c, 200, "inquiries", render.Data{"PageTitle": "客户询盘", "ActiveNav": "inquiries", "Inquiries": list, "Pagination": render.Paginate(base, page, 12, total)})
}

func (h *Handler) InquiryDetail(c *webman.Context) error { return h.inquiryAction(c, "") }
func (h *Handler) InquiryStatus(c *webman.Context) error { return h.inquiryAction(c, "status") }
func (h *Handler) InquiryRetry(c *webman.Context) error  { return h.inquiryAction(c, "retry") }
func (h *Handler) inquiryAction(c *webman.Context, action string) error {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("询盘不存在")
	}
	ctx := c.Request.Context()
	actor := h.currentUser(c)
	scope := int64(0)
	if !actor.IsAdmin() {
		scope = actor.ID
	}
	i, err := h.inquiries.GetAssigned(ctx, id, scope)
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("询盘不存在")
	}
	if err != nil {
		return err
	}
	a, err := h.inquiries.Assignment(ctx, id)
	if err != nil {
		return err
	}
	if scope != 0 && a.AgentID != scope {
		return webman.NotFound("询盘不存在")
	}
	var agents []services.Agent
	if actor.IsAdmin() {
		agents, err = h.inquiries.Agents(ctx)
	}
	if err != nil {
		return err
	}
	status := http.StatusOK
	if action != "" {
		msg := "邮件已重新入队"
		if action == "follow" {
			if actor.IsAdmin() {
				a.AgentID = formID(c.Post("agent"))
			} else if raw := c.Post("agent"); raw != "" && formID(raw) != scope {
				return webman.Forbidden("只有管理员可以分配询盘")
			}
			a.Due = c.Post("due")
			a.Note = c.Post("note")
			err = h.inquiries.Follow(ctx, id, actor, a)
			msg = "跟进记录已保存"
			if err == nil && a.AgentID > 0 && actor.IsAdmin() {
				h.notify(c, a.AgentID, "info", "询盘跟进安排", "请查看询盘 #"+itoa(id), "/admin/inquiries/"+itoa(id))
			}
		} else if action == "status" {
			err = h.inquiries.SetStatus(ctx, id, c.Post("status"), scope)
			msg = "询盘状态已更新"
		} else {
			err = h.inquiries.Retry(ctx, id)
		}
		if err == nil {
			h.recordAudit(c, nil, "inquiry."+action, msg, "inquiry", &id)
			return h.flash(c, "/admin/inquiries/"+itoa(id), middleware.FlashSuccess, msg)
		}
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("询盘不存在")
		}
		if _, ok := validationErrors(err); !ok {
			return err
		}
		status = http.StatusUnprocessableEntity
	}
	errs, _ := validationErrors(err)
	return h.render.Admin(c, status, "inquiry", render.Data{"PageTitle": "询盘 #" + itoa(id), "ActiveNav": "inquiries", "Assignment": a, "Agents": agents, "Inquiry": i, "Errors": fieldErrors(errs)})
}
