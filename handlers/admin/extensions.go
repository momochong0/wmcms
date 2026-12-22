package admin

import (
	"errors"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) Plugins(c *webman.Context) error {
	r := webman.MustResolve[*plugins.Registry]()
	ctx := c.Request.Context()
	m := r.Snapshot(ctx)
	entries := append([]plugins.Extension(nil), r.Entries...)
	for i := range entries {
		entries[i].Enabled = m[entries[i].Key]
	}
	packs, e := r.Packages(ctx, false)
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		if c.Post("kind") == "package" {
			e = r.Install(ctx, c.Post("name"), c.Post("action"), c.Post("manifest"))
		} else {
			e = r.Switch(ctx, c.Post("name"), c.Post("action"))
		}
	}
	return h.extensionPage(c, "plugins", "插件中心", render.Data{"Entries": entries, "Packs": packs, "Manifest": c.Post("manifest")}, e)
}
func (h *Handler) scope(c *webman.Context) int64 {
	if h.currentUser(c).IsAdmin() {
		return 0
	}
	return h.currentUser(c).ID
}
func (h *Handler) InquiryFile(c *webman.Context) error {
	id, _ := parseID(c.Param("id"))
	b, e := h.inquiries.File(c.Request.Context(), id, h.scope(c))
	if errors.Is(e, services.ErrNotFound) {
		return webman.NotFound("附件不存在")
	}
	if e != nil {
		return e
	}
	ext, e := services.AttachmentType(b)
	if e != nil {
		return e
	}
	c.WithHeader("Content-Disposition", "attachment; filename=inquiry-"+itoa(id)+"."+ext)
	c.WithHeader("Cache-Control", "private, no-store")
	return c.Blob(200, "application/octet-stream", b)
}
func (h *Handler) extensionPage(c *webman.Context, name, title string, d render.Data, e error) error {
	if errors.Is(e, services.ErrNotFound) {
		return webman.NotFound("记录不存在")
	}
	status := 200
	if e != nil {
		v, ok := validationErrors(e)
		if !ok {
			return e
		}
		d["Errors"] = fieldErrors(v)
		status = 422
	} else if c.Request.Method == "POST" {
		h.recordAudit(c, nil, "extension."+name, title, name, nil)
		return h.flash(c, c.Path(), middleware.FlashSuccess, "已保存")
	}
	d["PageTitle"] = title
	return h.render.Admin(c, status, name, d)
}
func (h *Handler) Documents(c *webman.Context) error {
	ctx := c.Request.Context()
	list, e := h.products.Documents(ctx, false, 0)
	if e != nil {
		return e
	}
	d := services.Document{Title: c.Post("title"), Label: c.Post("label"), ProductID: formID(c.Post("product"))}
	if c.Request.Method == "POST" {
		if id := formID(c.Post("remove")); id > 0 {
			e = h.products.RemoveDocument(ctx, id)
		} else {
			fh, err := c.UploadFile("file")
			if err != nil || fh == nil {
				e = services.ValidationErrors{"file": "请选择资料"}
			} else {
				var b []byte
				b, e = services.ReadAttachment(fh)
				if e == nil {
					e = h.products.AddDocument(ctx, d, b)
				}
			}
		}
	}
	return h.extensionPage(c, "documents", "下载中心", render.Data{"Documents": list, "Form": d}, e)
}
func (h *Handler) Blocks(c *webman.Context) error {
	ctx := c.Request.Context()
	list, e := h.products.Blocks(ctx, "", "", "", "")
	if e != nil {
		return e
	}
	var b services.Block
	if c.Query("source") != "" {
		b, e = h.products.SourceContent(ctx, c.Query("source"), formID(c.Query("id")))
		if errors.Is(e, services.ErrNotFound) {
			return webman.NotFound("原文不存在")
		}
		if e != nil {
			return e
		}
	}
	for _, item := range list {
		if item.ID == formID(c.Query("edit")) {
			b = item
		}
	}
	if c.Request.Method == "POST" {
		b = services.Block{Kind: c.Post("kind"), Lang: c.Post("lang"), Slug: c.Post("slug"), Title: c.Post("title"), Body: c.Post("body"), Published: c.Post("published") == "1"}
		e = h.products.SaveBlock(ctx, b)
	}
	return h.extensionPage(c, "blocks", "企业内容与落地页", render.Data{"Blocks": list, "Form": b}, e)
}
func (h *Handler) Analytics(c *webman.Context) error {
	start, end := c.Query("start"), c.Query("end")
	list, e := h.inquiries.Report(c.Request.Context(), start, end)
	if e == nil && c.Query("export") == "1" {
		rows := [][]string{{"维度", "取值", "总数", "成交", "成交率"}}
		for _, m := range list {
			rows = append(rows, []string{m.Group, m.Key, itoa(int64(m.Total)), itoa(int64(m.Won)), m.Rate()})
		}
		h.recordAudit(c, nil, "analytics.export", "导出营销统计", "analytics", nil)
		return csvFile(c, "marketing", rows)
	}
	return h.extensionPage(c, "analytics", "营销统计", render.Data{"Metrics": list, "Start": start, "End": end}, e)
}
func (h *Handler) Client(c *webman.Context) error {
	id, _ := parseID(c.Param("id"))
	ctx := c.Request.Context()
	var update *services.Profile
	var linkErr error
	if c.Request.Method == "POST" && c.Post("action") != "" {
		linkErr = h.inquiries.LinkContact(ctx, id, c.Post("contact"), c.Post("label"), c.Post("action"))
	} else if c.Request.Method == "POST" {
		update = &services.Profile{Grade: c.Post("grade"), Tags: c.Post("tags"), Owner: formID(c.Post("owner"))}
	}
	agents, e := h.inquiries.Agents(ctx)
	if e != nil {
		return e
	}
	p, e := h.inquiries.Profile(ctx, id, update)
	if e == nil {
		e = linkErr
	}
	if update != nil && e != nil {
		p.Tags = update.Tags
		p.Grade = update.Grade
		p.Owner = update.Owner
	}
	return h.extensionPage(c, "client", "客户详情", render.Data{"Profile": p, "ContactEmail": c.Post("contact"), "Label": c.Post("label"), "Agents": agents}, e)
}
func (h *Handler) Quote(c *webman.Context) error {
	id, _ := parseID(c.Param("id"))
	scope := h.scope(c)
	ctx := c.Request.Context()
	i, e := h.inquiries.GetAssigned(ctx, id, scope)
	if errors.Is(e, services.ErrNotFound) {
		return webman.NotFound("询盘不存在")
	}
	if e != nil {
		return e
	}
	list, e := h.inquiries.Quotes(ctx, id, scope)
	if e != nil {
		return e
	}
	if c.Request.Method == "GET" && c.Query("version") != "" {
		for _, q := range list {
			if q.ID == formID(c.Query("version")) {
				c.WithHeader("Cache-Control", "private, no-store")
				return h.render.Admin(c, 200, "quote_print", render.Data{"PageTitle": "打印预览", "Inquiry": i, "Quote": q, "Invoice": c.Query("pi") == "1"})
			}
		}
		return webman.NotFound("报价版本不存在")
	}
	q := services.Quote{Currency: "USD"}
	if c.Request.Method == "POST" {
		q = services.Quote{Currency: c.Post("currency"), Terms: c.Post("terms"), Lines: c.Post("lines")}
		saved := q
		d := c.Post("calculate") == "1"
		if d {
			saved.Lines, e = services.CalculateQuote(q.Lines)
		}
		if e == nil {
			e = h.inquiries.SaveQuote(ctx, id, scope, saved)
		}
	}
	return h.extensionPage(c, "quote", "报价版本", render.Data{"Inquiry": i, "Quotes": list, "Form": q}, e)
}

func (h *Handler) Assign(c *webman.Context) error {
	ctx := c.Request.Context()
	agents, e := h.inquiries.Agents(ctx)
	if e != nil {
		return e
	}
	ids := c.Post("ids")
	owner := formID(c.Post("owner"))
	if c.Request.Method == "POST" {
		e = h.inquiries.BatchAssign(ctx, ids, owner, h.currentUser(c).Name)
		if e == nil {
			h.notify(c, owner, "info", "批量分配询盘", "请查看新分配的询盘", "/admin/inquiries")
		}
	}
	return h.extensionPage(c, "assign", "批量分配", render.Data{"IDs": ids, "Owner": owner, "Agents": agents}, e)
}

func (h *Handler) Health(c *webman.Context) error {
	v, e := h.inquiries.Health(c.Request.Context())
	return h.extensionPage(c, "health", "站点健康", render.Data{"Health": v}, e)
}

func (h *Handler) Receipts(c *webman.Context) error {
	var update *services.Receipts
	if c.Request.Method == "POST" {
		update = &services.Receipts{ZH: c.Post("zh"), EN: c.Post("en")}
	}
	v, e := h.inquiries.ReceiptTemplates(c.Request.Context(), update)
	return h.extensionPage(c, "receipts", "回执模板", render.Data{"Form": v}, e)
}

func (h *Handler) History(c *webman.Context) error {
	ctx := c.Request.Context()
	kind := c.Param("kind")
	id := formID(c.Param("id"))
	items, e := h.products.ContentVersions(ctx, kind, id)
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		e = h.products.RestoreContent(ctx, kind, id, formID(c.Post("version")))
	}
	return h.extensionPage(c, "history", "内容历史", render.Data{"Items": items}, e)
}
