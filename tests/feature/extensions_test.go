package feature_test

import (
	"context"
	"errors"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/plugins"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestExtensions(t *testing.T) {
	t.Setenv("PLUGIN_DISPATCH", "true")
	t.Setenv("MAIL_ENABLED", "false")
	e := newTestEnv(t, false)
	ctx := context.Background()
	u, err := e.auth.CreateUser(ctx, "业务甲", "sales@example.org", "sales12345", models.RoleSales)
	if err != nil {
		t.Fatal(err)
	}
	a := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/plugins")
	for _, p := range []string{"/admin/plugins", "/admin/quality", "/admin/batch", "/admin/blocks", "/admin/documents", "/admin/analytics", "/en", "/en/search", "/en/articles", "/downloads", "/contact"} {
		t.Run(p, func(t *testing.T) { mustStatus(t, a.get(p), 200) })
	}
	v := e.client()
	page := v.get("/en/contact?utm_source=fair&utm_term=trade")
	mustContain(t, page, "Contact us", "Sample")
	m := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if len(m) != 2 {
		t.Fatal("缺少咨询编号")
	}
	form := url.Values{"csrf_token": {csrfFrom(t, page)}, "token": {m[1]}, "kind": {"sample"}, "name": {"TestBuyer"}, "phone": {"+00123"}, "email": {"client@example.org"}, "message": {"sample product"}}
	pdf := []byte("%PDF-1.4\n%%EOF")
	mustStatus(t, v.postMultipart("/en/contact", form, uploadFile{"attachment", "drawing.pdf", pdf}), 303)
	mustStatus(t, v.postForm("/en/contact", form), 303)
	var n int
	if err = e.db.QueryRow("SELECT count(*) FROM inquiries WHERE agent_id=?", u.ID).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	sales := e.login(u.Email, "sales12345")
	mustContain(t, sales.get("/admin/inquiries/1"), "+00123", "trade", "下载附件")
	mustContain(t, sales.get("/admin/inquiries/1/file"), "%PDF")
	mustContain(t, sales.get("/admin/inquiries?q=buyer&export=1"), "client@example.org")
	mustNotContain(t, sales.get("/admin/inquiries?country=Canada"), "TestBuyer")
	mustContain(t, a.get("/admin/clients/1"), "sample product")
	mustContain(t, a.get("/admin/analytics"), "fair", "trade")
	mustContain(t, a.get("/admin/analytics?export=1"), "成交率", "fair")
	mustNotContain(t, a.get("/admin/analytics?end=2000-01-01"), "fair")
	mustStatus(t, a.get("/admin/analytics?start=2026-01-01&end=2025-01-01"), 422)
	mustStatus(t, a.postForm("/admin/inquiries/1/quote", url.Values{"csrf_token": {csrf}, "currency": {"USD"}, "lines": {"ABC 100.00"}}), 303)
	mustContain(t, sales.get("/admin/inquiries/1/quote"), "ABC 100.00")
	mustContain(t, sales.get("/admin/inquiries/1/quote?version=1&pi=1"), "Proforma Invoice", "ABC 100.00")
	mustStatus(t, sales.get("/admin/inquiries/1/quote?version=222"), 404)
	calls := map[string]int{}
	mail := plugins.Mail{DB: e.db, Recipients: "ops@example.org,ops@example.org", Receipts: true, English: "Receipt {number}", Deliver: func(_ context.Context, _ int64, to, title, body string) error {
		calls[to]++
		if to == "client@example.org" {
			if !strings.Contains(body, "Receipt #1") {
				t.Error(body)
			}
			if calls[to] == 1 {
				return errors.New("模拟失败")
			}
		}
		return nil
	}}
	if mail.Send(ctx, 1) == nil || mail.Send(ctx, 1) != nil || calls[u.Email] != 1 || calls["ops@example.org"] != 1 || calls["client@example.org"] != 2 {
		t.Fatal(calls)
	}
	mustStatus(t, a.postForm("/admin/blocks", url.Values{"csrf_token": {csrf}, "lang": {"en"}, "kind": {"article"}, "slug": {"news"}, "title": {"Export news"}, "body": {"Showroom"}, "published": {"1"}}), 303)
	mustContain(t, v.get("/en/articles"), "Export news")
	mustContain(t, v.get("/sitemap.xml"), "/en/info/article/news")
	mustContain(t, v.get("/en/info/article/news"), "Showroom")
	mustStatus(t, a.postMultipart("/admin/documents", url.Values{"csrf_token": {csrf}, "title": {"Catalog"}}, uploadFile{"file", "catalog.pdf", pdf}), 303)
	mustContain(t, v.get("/downloads"), "Catalog")
	mustContain(t, v.get("/downloads/1"), "%PDF")
}
func TestBatchAndProductPaths(t *testing.T) {
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/batch")
	row := "sku1,电机,ABC,10,PCS,red,说明,CN,FOB,7,Motor,Motor details\n"
	v := url.Values{"csrf_token": {csrf}, "data": {plugins.ProductHeader + "\n" + row}, "action": {"preview"}}
	mustContain(t, a.postForm("/admin/batch", v), "校验通过")
	v.Set("action", "import")
	v.Set("data", plugins.ProductHeader+"\n"+row+row)
	mustStatus(t, a.postForm("/admin/batch", v), 422)
	mustNotContain(t, a.get("/admin/products"), "sku1")
	v.Set("data", plugins.ProductHeader+"\n"+row)
	mustStatus(t, a.postForm("/admin/batch", v), 303)
	mustContain(t, a.get("/admin/batch?export=1"), "sku1")
	p := url.Values{"csrf_token": {csrf}, "name": {"电机"}, "sku": {"sku1"}, "model": {"ABC"}, "units": {"PCS"}, "specs": {"red"}, "moq": {"10"}, "extra_Variants": {"red|ABC-R|2|12|7"}, "status": {"published"}, "extra_Slug": {"red-motor"}, "en_name": {"Motor"}, "extra_EnTitle": {"SEO Motor"}}
	mustStatus(t, a.postForm("/admin/products/1", p), 303)
	c := e.client()
	mustStatus(t, c.get("/en/products/1"), 301)
	page := c.get("/en/products/red-motor")
	mustContain(t, page, "SEO Motor", "ABC-R", "application/ld+json")
	mustContain(t, c.get("/sitemap.xml"), "/en/products/red-motor")
	mustStatus(t, c.postForm("/en/inquiry/basket", url.Values{"csrf_token": {csrfFrom(t, page)}, "product_id": {"1"}, "revision": {"2"}, "spec": {"red"}, "quantity": {"2"}, "unit": {"PCS"}, "action": {"add"}}), 303)
	mustContain(t, c.get("/en/inquiry"), "ABC-R")
	mustContain(t, c.get("/en/compare?id=1"), "Motor", "Compare products")
	mustStatus(t, a.postForm("/admin/products/1/copy", url.Values{"csrf_token": {csrf}, "sku": {"CLONE"}}), 303)
	mustContain(t, a.get("/admin/products"), "CLONE")
	mustStatus(t, c.get("/products/2"), 404)
	p.Set("extra_Slug", "new-motor")
	mustStatus(t, a.postForm("/admin/products/1", p), 303)
	old := c.get("/en/products/red-motor")
	mustStatus(t, old, 301)
	if old.Header().Get("Location") != "/en/products/new-motor" {
		t.Fatal(old.Header())
	}
}
func TestDisabledPlugins(t *testing.T) {
	for _, key := range []string{"QUALITY", "DOCUMENTS", "CONTENT", "BATCH", "QUOTES", "CRM", "ANALYTICS"} {
		t.Setenv("PLUGIN_"+key, "false")
	}
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	for _, p := range []string{"/admin/quality", "/admin/batch", "/admin/documents", "/admin/analytics", "/admin/blocks", "/downloads", "/en/articles"} {
		mustStatus(t, a.get(p), 404)
	}
	mustStatus(t, a.get("/products"), 200)
	mustStatus(t, a.get("/contact"), 200)
}

func TestDispatchRules(t *testing.T) {
	t.Setenv("MAIL_ENABLED", "false")
	t.Setenv("PLUGIN_DISPATCH", "true")
	t.Setenv("TRADE_ASSIGN_RULES", "country:Canada=99999;country:Canada=1;language:en=2")
	env := newTestEnv(t, false)
	c := env.client()
	p := c.get("/en/contact")
	match := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(p.Body.String())
	if len(match) != 2 {
		t.Fatal("缺少咨询编号")
	}
	mustStatus(t, c.postForm("/en/contact", url.Values{"csrf_token": {csrfFrom(t, p)}, "token": {match[1]}, "name": {"Test"}, "email": {"test@example.org"}, "message": {"Inquiry"}, "country": {"canada"}}), 303)
	var owner int64
	if e := env.db.QueryRow("SELECT agent_id FROM inquiries").Scan(&owner); e != nil || owner != env.adminID {
		t.Fatal(owner, e)
	}
	if _, e := plugins.Rules("country:UK=abc"); e == nil {
		t.Fatal("应拒绝错误配置")
	}
}
