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
	p := models.Product{Details: models.ProductDetails{Price: c.Post("extra_Price"), Currency: c.Post("extra_Currency"), Tiers: c.Post("extra_Tiers"), Capacity: c.Post("extra_Capacity"), Port: c.Post("extra_Port"), Payment: c.Post("extra_Payment"), Packaging: c.Post("extra_Packaging"), Sample: c.Post("extra_Sample"), OEM: c.Post("extra_OEM"), ODM: c.Post("extra_ODM"), Custom: c.Post("extra_Custom"), Warranty: c.Post("extra_Warranty"), Certificates: c.Post("extra_Certificates"), HSCode: c.Post("extra_HSCode"), Weight: c.Post("extra_Weight"), Dimensions: c.Post("extra_Dimensions"), Tags: c.Post("extra_Tags"), Slug: c.Post("extra_Slug"), Title: c.Post("extra_Title"), Description: c.Post("extra_Description"), EnTitle: c.Post("extra_EnTitle"), EnDescription: c.Post("extra_EnDescription"), EnParams: c.Post("extra_EnParams"), Variants: c.Post("extra_Variants")}, CatalogData: models.CatalogData{CategoryID: formID(c.Post("category_id")), BrandID: formID(c.Post("brand_id")), TemplateID: formID(c.Post("template_id")), Gallery: c.Post("gallery"), Parameters: c.Post("parameters"), EnglishName: c.Post("en_name"), EnglishDescription: c.Post("en_description"), EnglishOrigin: c.Post("en_origin"), EnglishTerms: c.Post("en_terms"), EnglishLead: c.Post("en_lead")}, Name: c.Post("name"), Model: c.Post("model"), SKU: c.Post("sku"), MOQ: moq, Units: c.Post("units"), Specs: c.Post("specs"), LeadTime: c.Post("lead_time"), Terms: c.Post("terms"), Origin: c.Post("origin"), Description: c.Post("description"), Status: c.Post("status")}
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
	q := c.Request.URL.Query()
	q.Del("page")
	q.Del("export")
	if len(q) > 0 {
		base += "?" + q.Encode()
	}
	f := services.InquiryFilter{Page: page, Scope: h.scope(c), Unsent: unsent, Q: c.Query("q"), Country: c.Query("country"), Status: c.Query("status"), Product: c.Query("product"), Agent: c.Query("agent"), Start: c.Query("start"), End: c.Query("end"), Due: c.Query("due")}
	ctx := c.Request.Context()
	if c.Query("export") == "1" {
		rows := [][]string{{"编号", "客户", "邮箱", "公司", "地区", "状态", "时间"}}
		for f.Page = 1; ; f.Page++ {
			list, n, e := h.inquiries.Filter(ctx, f)
			if e != nil {
				return e
			}
			for _, i := range list {
				rows = append(rows, []string{itoa(i.ID), i.Name, i.Email, i.Company, i.Country, i.StatusText(), i.CreatedAt.Format("2006-01-02 15:04")})
			}
			if f.Page*12 >= n {
				break
			}
		}
		h.recordAudit(c, nil, "inquiry.export", "导出询盘", "inquiry", nil)
		return csvFile(c, "inquiries", rows)
	}
	list, total, err := h.inquiries.Filter(ctx, f)
	if err != nil {
		return err
	}
	work, err := h.inquiries.Workload(ctx, f.Scope)
	if err != nil {
		return err
	}
	return h.render.Admin(c, 200, "inquiries", render.Data{"Work": work, "PageTitle": "客户询盘", "ActiveNav": "inquiries", "Filter": f, "Inquiries": list, "Pagination": render.Paginate(base, page, 12, total)})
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
	var deliveries []services.Delivery
	if actor.IsAdmin() {
		deliveries, err = h.inquiries.DeliveryHistory(ctx, id)
		if err != nil {
			return err
		}
	}
	return h.render.Admin(c, status, "inquiry", render.Data{"Deliveries": deliveries, "PageTitle": "询盘 #" + itoa(id), "ActiveNav": "inquiries", "Assignment": a, "Agents": agents, "Inquiry": i, "Errors": fieldErrors(errs)})
}
