package site

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) origin(c *webman.Context) string {
	if h.publicURL != "" {
		return h.publicURL
	}
	return baseURL(c)
}
func tradePrefix(c *webman.Context) string {
	if strings.HasPrefix(c.Request.URL.Path, "/en/") {
		return "/en"
	}
	return ""
}
func rememberSource(c *webman.Context) {
	for _, k := range []string{"utm_source", "utm_campaign"} {
		if v := strings.TrimSpace(c.Query(k)); v != "" && len(v) <= 100 && c.Session().String(k) == "" {
			c.Session().Set(k, v)
		}
	}
}

var phoneNumber = regexp.MustCompile(`^[1-9][0-9]{6,14}$`)

func (h *Handler) ProductsIndex(c *webman.Context) error {
	page := c.QueryInt("page", 1)
	rememberSource(c)
	prefix := tradePrefix(c)
	en := prefix != ""
	title := "产品中心"
	if en {
		title = "Products"
	}
	f := services.ProductFilter{Query: c.Query("q"), Category: c.Query("category"), Brand: c.Query("brand"), Parameter: c.Query("parameter"), Value: c.Query("value"), English: en}
	entries, err := h.products.Catalog(c.Request.Context())
	if err != nil {
		return err
	}
	params := url.Values{}
	for _, k := range []string{"q", "category", "brand", "parameter", "value"} {
		if v := c.Query(k); v != "" {
			params.Set(k, v)
		}
	}
	base := prefix + "/products"
	if len(params) > 0 {
		base += "?" + params.Encode()
	}
	list, total, err := h.products.Search(c.Request.Context(), true, page, f)
	if err != nil {
		return err
	}
	pg := render.Paginate(base, page, 12, total)
	if pg.Page > 1 {
		params.Set("page", strconv.Itoa(pg.Page))
	}
	canonical := h.origin(c) + prefix + "/products"
	if len(params) > 0 {
		canonical += "?" + params.Encode()
	}
	data := render.Data{"Canonical": canonical, "Pagination": pg, "PageTitle": title, "Filter": f, "English": en, "Prefix": prefix, "Catalog": entries, "Products": list}
	if len(params) == 0 {
		data["AlternateEN"] = h.origin(c) + "/en/products"
		data["AlternateZH"] = h.origin(c) + "/products"
	}
	return h.render.Public(c, http.StatusOK, "products", data)

}

func (h *Handler) ShowProduct(c *webman.Context) error {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	p, err := h.products.PublicDetail(c.Request.Context(), id, tradePrefix(c) != "")
	if errors.Is(err, services.ErrNotFound) {
		if tradePrefix(c) != "" {
			return h.render.Public(c, 404, "404", render.Data{"PageTitle": "Product unavailable", "English": true, "ErrorTitle": "Product unavailable", "ErrorText": "This product is unavailable in English."})
		}
		return h.render.Err(c, 404, "产品不存在", "该产品不存在或已下架。")
	}
	if err != nil {
		return err
	}
	rememberSource(c)
	basketOwner(c)
	prefix := tradePrefix(c)
	en := prefix != ""
	path := "/products/" + strconv.FormatInt(id, 10)
	origin := h.origin(c)
	link := origin + prefix + path
	alternate := ""
	if p.EnglishName != "" {
		alternate = origin + "/en" + path
	}
	wa := ""
	if phoneNumber.MatchString(h.whatsapp) {
		wa = "https://wa.me/" + h.whatsapp + "?text=" + url.QueryEscape(p.Name+" / "+p.Model+" "+link)
	}
	imageURL := ""
	if len(p.Images) > 0 {
		imageURL = origin + "/media/" + p.Images[0]
	}
	return h.render.Public(c, http.StatusOK, "product", render.Data{"ImageURL": imageURL, "Prefix": prefix, "English": en, "Canonical": link, "AlternateZH": origin + path, "AlternateEN": alternate, "WhatsApp": wa, "PageTitle": p.Name, "Product": p, "MetaDescription": render.Excerpt(p.Description, 160)})
}

// 只在会话保存随机标识，避免多个页面操作相互覆盖。
func basketOwner(c *webman.Context) string {
	s := c.Session()
	owner := s.String("inquiry_owner")
	if owner == "" {
		owner = rand.Text()
		s.Set("inquiry_owner", owner)
	}
	return owner
}

func (h *Handler) Basket(c *webman.Context) error { return h.showBasket(c, models.Contact{}, nil) }
func (h *Handler) showBasket(c *webman.Context, contact models.Contact, cause error) error {
	status := http.StatusOK
	var errs services.ValidationErrors
	if cause != nil {
		if !errors.As(cause, &errs) {
			return cause
		}
		status = http.StatusUnprocessableEntity
	}
	b, err := h.inquiries.Basket(c.Request.Context(), basketOwner(c))
	if err != nil {
		return err
	}
	title := "询价篮"
	if tradePrefix(c) != "" {
		title = "Inquiry list"
		for i, item := range b.Items {
			if item.EnglishName != "" {
				b.Items[i].Name = item.EnglishName
			}
		}
		for key := range errs {
			msg := map[string]string{"email": "Enter a valid email address.", "name": "Enter your name (up to 100 characters).", "message": "Enter your requirements (up to 4000 characters).", "company": "Company name is too long.", "country": "Country or region is too long.", "quantity": "Check the minimum quantity and the maximum of 1000000."}[key]
			if msg == "" {
				msg = "Check your inquiry list. Please remove and reselect any changed or unavailable products."
			}
			errs[key] = msg
		}
	}
	c.WithHeader("Cache-Control", "private, no-store")
	return h.render.Public(c, status, "inquiry", render.Data{"NoIndex": true, "Prefix": tradePrefix(c), "English": tradePrefix(c) != "", "PageTitle": title, "Basket": b, "Form": contact, "Errors": errs})
}

func (h *Handler) ChangeBasket(c *webman.Context) error {
	id, _ := strconv.ParseInt(c.Post("product_id"), 10, 64)
	rev, _ := strconv.Atoi(c.Post("revision"))
	qty, _ := strconv.Atoi(c.Post("quantity"))
	index, err := strconv.Atoi(c.Post("index"))
	if err != nil {
		index = -1
	}
	change := services.BasketChange{Token: c.Post("token"), Action: c.Post("action"), Index: index, Item: models.InquiryItem{ProductID: id, Revision: rev, Quantity: qty, Spec: c.Post("spec"), Unit: c.Post("unit")}}
	if err = h.inquiries.Change(c.Request.Context(), basketOwner(c), change); err != nil {
		return h.showBasket(c, models.Contact{}, err)
	}
	msg := "询价篮已更新"
	if tradePrefix(c) != "" {
		msg = "Inquiry list updated"
	}
	middleware.Flash(c, middleware.FlashSuccess, msg)
	return c.Redirect(http.StatusSeeOther, tradePrefix(c)+"/inquiry")
}

func (h *Handler) SubmitInquiry(c *webman.Context) error {
	in := models.Contact{Source: c.Session().String("utm_source"), Campaign: c.Session().String("utm_campaign"), Name: c.Post("name"), Email: c.Post("email"), Company: c.Post("company"), Country: c.Post("country"), Message: c.Post("message")}
	ctx := c.Request.Context()
	id, created, err := h.inquiries.Submit(ctx, basketOwner(c), c.Post("token"), in)
	if err != nil {
		return h.showBasket(c, in, err)
	}
	if created {
		if _, e := h.notifications.NotifyAdmins(ctx, "inquiry.created", "收到新询盘", fmt.Sprintf("询盘 #%d 待处理", id), fmt.Sprintf("/admin/inquiries/%d", id)); e != nil {
			h.logger.Warnf("询盘 #%d 站内通知失败: %v", id, e)
		}
	}
	msg := "询盘 #%d 已收到，我们会通过邮箱与您联系。"
	if tradePrefix(c) != "" {
		msg = "Inquiry #%d received. We will contact you by email."
	}
	middleware.Flash(c, middleware.FlashSuccess, fmt.Sprintf(msg, id))
	return c.Redirect(http.StatusSeeOther, tradePrefix(c)+"/inquiry")
}
