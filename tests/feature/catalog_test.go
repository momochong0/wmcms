package feature_test

import (
	"context"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/services"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestTradeCatalogAndCRM(t *testing.T) {
	t.Setenv("APP_URL", "https://store.example.org")
	t.Setenv("TRADE_WHATSAPP", "12345678901")
	t.Setenv("BACKUP_DAILY", "false")
	t.Setenv("MAIL_ENABLED", "false")
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/catalog")
	post := func(path string, v url.Values, want int) {
		t.Helper()
		v.Set("csrf_token", csrf)
		mustStatus(t, a.postForm(path, v), want)
	}
	post("/admin/catalog", url.Values{"name": {"五金"}, "kind": {"category"}}, 303)
	post("/admin/catalog", url.Values{"name": {"配件"}, "kind": {"category"}, "parent": {"1"}}, 303)
	post("/admin/catalog", url.Values{"name": {"五金"}, "kind": {"category"}, "parent": {"2"}, "id": {"1"}}, 422)
	post("/admin/catalog", url.Values{"name": {"工具参数"}, "kind": {"template"}, "fields": {"Power\nVoltage"}}, 303)
	post("/admin/catalog", url.Values{"name": {"品牌甲"}, "kind": {"brand"}, "english": {"ProBrand"}}, 303)
	v := url.Values{"name": {"电钻"}, "sku": {"XX"}, "model": {"ZZ"}, "status": {"published"}, "units": {"PCS"}, "moq": {"1"}, "category_id": {"2"}, "brand_id": {"4"}, "template_id": {"3"}, "en_name": {"Drill"}, "en_description": {"Steel drill"}}
	post("/admin/products", v, 422)
	v.Set("parameters", "Voltage=220V\nPower=120W")
	post("/admin/products", v, 303)
	mustContain(t, a.get("/admin/products/1/edit"), "Drill", "工具参数")
	other := url.Values{"name": {"待译示例"}, "sku": {"ZX"}, "model": {"AZ"}, "status": {"published"}, "units": {"PCS"}, "moq": {"1"}}
	post("/admin/products", other, 303)
	waiting := a.get("/admin/products?translation=missing")
	mustContain(t, waiting, "待译示例", "填写译文")
	mustNotContain(t, waiting, "电钻")
	c := e.client()
	mustStatus(t, c.get("/en/products/2"), 404)
	mustNotContain(t, c.get("/en/products"), "待译示例")
	mustNotContain(t, c.get("/sitemap.xml"), "/en/products/2")
	mustContain(t, c.get("/products?category=1&brand=4&parameter=Power&value=120W&q=ZZ"), "电钻")
	mustNotContain(t, c.get("/products?parameter=Power&value=12W"), "电钻")
	mustContain(t, c.get("/en/products"), "Drill", "Request a quote")
	detail := c.get("/en/products/1?utm_source=fair&utm_campaign=expo")
	mustContain(t, detail, "Steel drill", "ProBrand", "hreflang=\"en\"", "https://wa.me/12345678901", "120W")
	mustContain(t, c.get("/sitemap.xml"), "https://store.example.org/en/products/1")
	mustStatus(t, c.postForm("/en/inquiry/basket", url.Values{"csrf_token": {csrfFrom(t, detail)}, "product_id": {"1"}, "revision": {"1"}, "action": {"add"}, "quantity": {"1"}, "unit": {"PCS"}}), 303)
	basket := c.get("/en/inquiry")
	mustContain(t, basket, "Send inquiry", "noindex,nofollow")
	var token string
	if err := e.db.QueryRow("SELECT token FROM inquiry_baskets").Scan(&token); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, c.postForm("/en/inquiry", url.Values{"token": {token}, "csrf_token": {csrfFrom(t, basket)}, "name": {"Sam"}, "email": {"sam@example.org"}, "message": {"Test"}}), 303)
	follow := url.Values{"agent": {strconv.FormatInt(e.editorID, 10)}, "note": {"待报价"}, "due": {"2020-02-02T09:00"}}
	post("/admin/inquiries/1/follow", follow, 422)
	follow.Set("agent", strconv.FormatInt(e.adminID, 10))
	post("/admin/inquiries/1/follow", follow, 303)
	mustContain(t, a.get("/admin/inquiries/1"), "待报价", "fair")
	s := webman.MustResolve[*services.Inquiries]()
	for _, want := range []int{1, 0} {
		n, err := s.Remind(context.Background(), time.Now(), webman.MustResolve[*services.Notifications]())
		if err != nil || n != want {
			t.Fatalf("到期提醒 %d %v", n, err)
		}
	}
	post("/admin/customers", url.Values{"id": {"1"}, "note": {"优先客户"}}, 303)
	mustContain(t, a.get("/admin/customers?q=sam"), "优先客户", "expo", "fair")
	mustStatus(t, e.login("editor@example.com", "editor12345").get("/admin/customers"), 403)
}
