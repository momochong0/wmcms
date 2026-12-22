package site

import (
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/momochong0/wmcms/plugins"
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
	if c.Session().String("landing") == "" && len(c.Path()) <= 300 {
		c.Session().Set("landing", c.Path())
		if ref, e := url.Parse(c.Request.Referer()); e == nil && len(ref.Hostname()) <= 255 {
			c.Session().Set("referrer_host", ref.Hostname())
		}
	}
	for _, k := range []string{"utm_source", "utm_campaign", "utm_medium", "utm_content", "utm_term"} {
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
	f := services.ProductFilter{Second: c.Query("parameter2"), SecondValue: c.Query("value2"), Query: c.Query("q"), Category: c.Query("category"), Brand: c.Query("brand"), Parameter: c.Query("parameter"), Value: c.Query("value"), English: en}
	if plugins.Active(c, "search") {
		f.Range = c.Query("range")
		f.Min = c.Query("min")
		f.Max = c.Query("max")
		f.Synonyms = webman.MustResolve[*plugins.Registry]().Synonyms
	}
	entries, err := h.products.Catalog(c.Request.Context())
	if err != nil {
		return err
	}
	params := url.Values{}
	for _, k := range []string{"q", "category", "brand", "parameter", "value", "parameter2", "value2", "range", "min", "max"} {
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
	if plugins.Active(c, "analytics") && f.Query != "" && total == 0 {
		_ = h.products.CountEvent(c.Request.Context(), "无结果搜索", "全部")
	}
	pg := render.Paginate(base, page, 12, total)
	if pg.Page > 1 {
		params.Set("page", strconv.Itoa(pg.Page))
	}
	canonical := h.origin(c) + prefix + "/products"
	if len(params) > 0 {
		canonical += "?" + params.Encode()
	}
	f.Synonyms = ""
	data := render.Data{"Canonical": canonical, "Pagination": pg, "PageTitle": title, "Filter": f, "English": en, "Prefix": prefix, "Catalog": entries, "Products": list}
	if plugins.Active(c, "search") && len(params) == 0 {
		suggestions, e := h.products.Suggestions(c.Request.Context(), en)
		if e != nil {
			return e
		}
		data["Suggestions"] = suggestions
	}
	if len(params) == 0 {
		data["AlternateEN"] = h.origin(c) + "/en/products"
		data["AlternateZH"] = h.origin(c) + "/products"
	}
	return h.render.Public(c, http.StatusOK, "products", data)

}

func (h *Handler) ShowProduct(c *webman.Context) error {
	id, err := h.products.ResolveKey(c.Request.Context(), c.Param("id"))
	if err != nil {
		return err
	}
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
	path := "/products/" + p.PathKey()
	if p.PathKey() != c.Param("id") {
		dest := prefix + path
		if c.Request.URL.RawQuery != "" {
			dest += "?" + c.Request.URL.RawQuery
		}
		return c.Redirect(301, dest)
	}
	origin := h.origin(c)
	link := origin + prefix + path
	alternate := ""
	if p.EnglishName != "" {
		alternate = origin + "/en" + path
	}
	if plugins.Active(c, "analytics") {
		_ = h.products.ViewProduct(c.Request.Context(), id)
	}
	var docs []services.Document
	if plugins.Active(c, "documents") {
		docs, err = h.products.Documents(c.Request.Context(), true, id)
		if err != nil {
			return err
		}
	}
	wa := ""
	if phoneNumber.MatchString(h.whatsapp) {
		wa = "https://wa.me/" + h.whatsapp + "?text=" + url.QueryEscape(p.Name+" / "+p.Model+" "+link)
	}
	imageURL := ""
	if len(p.Images) > 0 {
		imageURL = origin + "/media/" + p.Images[0]
	}
	title, description := p.Details.Title, p.Details.Description
	if en {
		title, description = p.Details.EnTitle, p.Details.EnDescription
	}
	if title == "" {
		title = p.Name
	}
	if description == "" {
		description = render.Excerpt(p.Description, 160)
	}
	schema := map[string]any{"@context": "https://schema.org", "@type": "Product", "name": p.Name, "description": description, "sku": p.SKU, "url": link}
	if imageURL != "" {
		schema["image"] = imageURL
	}
	return h.render.Public(c, http.StatusOK, "product", render.Data{"Schema": schema, "Documents": docs, "ImageURL": imageURL, "Prefix": prefix, "English": en, "Canonical": link, "AlternateZH": origin + path, "AlternateEN": alternate, "WhatsApp": wa, "PageTitle": title, "Product": p, "MetaDescription": description})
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

var requestKinds = []struct{ Key, ZH, EN string }{{"quote", "询价", "Quote"}, {"general", "一般咨询", "General"}, {"sample", "样品", "Sample"}, {"custom", "定制", "OEM / ODM"}, {"catalog", "资料索取", "Catalog"}, {"partner", "代理合作", "Partnership"}}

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
	if tradePrefix(c) != "" {
		for key := range errs {
			msg := map[string]string{"custom": "Please check the extra fields.", "file": "Choose a PDF, JPEG or PNG up to 5 MB.", "token": "Please refresh this form.", "contact": "Contact details too long.", "email": "Enter a valid email address.", "name": "Enter your name (up to 100 characters).", "message": "Enter your requirements (up to 4000 characters).", "company": "Company name is too long.", "country": "Country or region is too long.", "quantity": "Check the minimum quantity and the maximum of 1000000."}[key]
			if msg == "" {
				msg = "Check your inquiry list. Please remove and reselect any changed or unavailable products."
			}
			errs[key] = msg
		}
	}
	direct := strings.HasSuffix(c.Path(), "/contact")
	if direct {
		token := c.Session().String("contact_token")
		if token == "" {
			token = rand.Text()
			c.Session().Set("contact_token", token)
		}
		title := "联系我们"
		if tradePrefix(c) != "" {
			title = "Contact us"
		}
		return h.render.Public(c, status, "contact", render.Data{"PageTitle": title, "RequestKinds": requestKinds, "Form": contact, "Errors": errs, "Token": token, "Prefix": tradePrefix(c), "English": tradePrefix(c) != ""})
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

	}
	c.WithHeader("Cache-Control", "private, no-store")
	return h.render.Public(c, status, "inquiry", render.Data{"NoIndex": true, "Prefix": tradePrefix(c), "English": tradePrefix(c) != "", "PageTitle": title, "Basket": b, "RequestKinds": requestKinds, "Form": contact, "Errors": errs})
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
	if plugins.Active(c, "analytics") && change.Action == "add" {
		_ = h.products.CountEvent(c.Request.Context(), "加入询价篮", strconv.FormatInt(id, 10))
	}
	msg := "询价篮已更新"
	if tradePrefix(c) != "" {
		msg = "Inquiry list updated"
	}
	if plugins.Active(c, "tracking") && c.Post("action") == "add" {
		c.Session().Set("trade_event", "add_to_cart")
	}
	middleware.Flash(c, middleware.FlashSuccess, msg)
	return c.Redirect(http.StatusSeeOther, tradePrefix(c)+"/inquiry")
}

func (h *Handler) Contact(c *webman.Context) error {
	rememberSource(c)
	basketOwner(c)
	c.WithHeader("Cache-Control", "private, no-store")
	if c.Request.Method == "POST" {
		return h.SubmitInquiry(c)
	}
	return h.showBasket(c, models.Contact{}, nil)
}
func (h *Handler) SubmitInquiry(c *webman.Context) error {
	in := models.Contact{Source: c.Session().String("utm_source"), Campaign: c.Session().String("utm_campaign"), Name: c.Post("name"), Email: c.Post("email"), Company: c.Post("company"), Country: c.Post("country"), Message: c.Post("message")}
	ctx := c.Request.Context()
	in.Info = models.ContactInfo{Phone: c.Post("phone"), WhatsApp: c.Post("whatsapp"), Port: c.Post("port"), Website: c.Post("website"), Kind: c.Post("kind"), Language: "zh", Medium: c.Session().String("utm_medium"), Content: c.Session().String("utm_content"), Term: c.Session().String("utm_term"), Landing: c.Session().String("landing")}
	if tradePrefix(c) != "" {
		in.Info.Language = "en"
	}
	if lang := c.Session().String("store_language"); lang != "" && tradePrefix(c) == "" && plugins.Active(c, "locales") {
		in.Info.Language = lang
	}
	if fh, e := c.UploadFile("attachment"); e == nil && fh != nil {
		var err error
		in.Attachment, err = services.ReadAttachment(fh)
		if err != nil {
			return h.showBasket(c, in, err)
		}
	}
	submit := h.inquiries.Submit
	target := "/inquiry"
	token := c.Post("token")
	if strings.HasSuffix(c.Path(), "/contact") {
		target = "/contact"
		submit = h.inquiries.Contact
		if token == "" || token != c.Session().String("contact_token") && token != c.Session().String("last_contact") {
			return h.showBasket(c, in, services.ValidationErrors{"token": "请刷新表单 / Refresh this form"})
		}
	}
	in.Info.Device = "desktop"
	ua := strings.ToLower(c.Request.UserAgent())
	if strings.Contains(ua, "mobile") || strings.Contains(ua, "android") {
		in.Info.Device = "mobile"
	}
	in.Info.Referrer = c.Session().String("referrer_host")
	in.Info.Custom = map[string]string{}
	invalid := false
	for _, field := range webman.MustResolve[*plugins.Registry]().Fields {
		v := strings.TrimSpace(c.Post("extra_" + field.Key))
		in.Info.Custom[field.Key] = v
		if field.Required && v == "" || len([]rune(v)) > 300 {
			invalid = true
		}
	}
	if invalid {
		return h.showBasket(c, in, services.ValidationErrors{"custom": "请填写必填扩展字段，每项最多 300 字"})
	}
	id, created, err := submit(ctx, basketOwner(c), token, in)
	if err != nil {
		return h.showBasket(c, in, err)
	}
	if created && target == "/contact" {
		c.Session().Set("last_contact", token)
		c.Session().Set("contact_token", rand.Text())
	}
	if created && (h.inquiries.Spam == nil || !h.inquiries.Spam(in.Message)) {
		if plugins.Active(c, "tracking") {
			c.Session().Set("trade_event", "generate_lead")
		}
		if plugins.Active(c, "analytics") {
			_ = h.products.CountEvent(ctx, "成功提交", in.Info.Language+"/"+in.Info.Kind)
		}

		if plugins.Active(c, "dispatch") {
			if a, e := h.inquiries.Assignment(ctx, id); e == nil && a.AgentID > 0 {
				_, _ = h.notifications.Notify(ctx, a.AgentID, "info", "新询盘已分配", "请及时跟进", fmt.Sprintf("/admin/inquiries/%d", id))
			}
		}
		if _, e := h.notifications.NotifyAdmins(ctx, "inquiry.created", "收到新询盘", fmt.Sprintf("询盘 #%d 待处理", id), fmt.Sprintf("/admin/inquiries/%d", id)); e != nil {
			h.logger.Warnf("询盘 #%d 站内通知失败: %v", id, e)
		}
	}
	msg := "询盘 #%d 已收到，我们会通过邮箱与您联系。"
	if tradePrefix(c) != "" {
		msg = "Inquiry #%d received. We will contact you by email."
	}
	middleware.Flash(c, middleware.FlashSuccess, fmt.Sprintf(msg, id))
	return c.Redirect(http.StatusSeeOther, tradePrefix(c)+target)
}
