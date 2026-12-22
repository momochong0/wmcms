package feature_test

import (
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
	"github.com/pquerna/otp/totp"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestWorkflowProducts(t *testing.T) {
	t.Setenv("TRADE_SYNONYMS", "motor,engine")
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	c := e.client()
	csrf := pageCSRF(t, a, "/admin/products")
	v := url.Values{"csrf_token": {csrf}, "name": {"Motor A"}, "en_name": {"Blue Motor"}, "sku": {"00030"}, "model": {"M10"}, "moq": {"1"}, "units": {"pcs"}, "status": {"published"}, "parameters": {"type=rotary\nsize=2.5"}}
	mustStatus(t, a.postForm("/admin/products", v), 303)
	mustContain(t, c.get("/products?q=engine&range=size&min=2&max=3"), "00030")
	mustNotContain(t, c.get("/products?range=size&min=3"), "00030")
	mustContain(t, a.get("/admin/health"), "SQLite")
	mustContain(t, a.get("/admin/quality"), "审核通过")
	mustStatus(t, a.postForm("/admin/quality", url.Values{"csrf_token": {csrf}, "id": {"1"}, "revision": {"1"}}), 303)
	b := a.get("/admin/batch?export=1&format=xlsx")
	txt, err := plugins.WorkbookCSV(b.Body.Bytes())
	if err != nil || !strings.Contains(txt, "00030") {
		t.Fatal(err, txt)
	}
	v.Set("name", "Motor B")
	mustStatus(t, a.postForm("/admin/products/1", v), 303)
	mustContain(t, a.get("/admin/quality"), "原版本已变更")
	mustContain(t, a.get("/admin/products/1/versions"), "Motor A")
	act := url.Values{"csrf_token": {csrf}, "action": {"restore"}, "revision": {"1"}}
	mustStatus(t, a.postForm("/admin/products/1/versions", act), 303)
	mustContain(t, a.get("/admin/products"), "Motor A", "草稿")
	mustStatus(t, c.get("/products/1"), 404)
	act.Set("action", "trash")
	mustStatus(t, a.postForm("/admin/products/1/versions", act), 303)
	mustContain(t, a.get("/admin/products/trash"), "Motor A")
	mustNotContain(t, a.get("/admin/products"), "Motor A")
	mustStatus(t, a.postForm("/admin/products/1", v), 422)
	act.Set("action", "recover")
	mustStatus(t, a.postForm("/admin/products/1/versions", act), 303)
	mustContain(t, a.get("/admin/products"), "Motor A")
}
func TestWorkflowCRM(t *testing.T) {
	t.Setenv("PLUGIN_FORMS", "true")
	t.Setenv("TRADE_FIELDS", "budget|预算|Budget|required")
	t.Setenv("PLUGIN_ANTISPAM", "true")
	t.Setenv("TRADE_SPAM_TERMS", "spam text")
	t.Setenv("PLUGIN_TRACKING", "true")
	t.Setenv("GA4_ID", "G-TEST")
	t.Setenv("PLUGIN_RECEIPTS", "true")
	t.Setenv("MAIL_ENABLED", "false")
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/assign")
	c := e.client()
	for i, email := range []string{"one@example.org", "two@example.org", "bad@example.org"} {
		page := c.get("/contact")
		mustContain(t, page, "预算", "privacy-choice")
		match := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
		if len(match) != 2 {
			t.Fatal("无令牌")
		}
		v := url.Values{"csrf_token": {csrfFrom(t, page)}, "name": {"Client"}, "email": {email}, "message": {"request"}, "token": {match[1]}}
		mustStatus(t, c.postForm("/contact", v), 422)
		v.Set("extra_budget", "USD 200")
		if i == 2 {
			v.Set("message", "spam text")
		}
		mustStatus(t, c.postForm("/contact", v), 303)
		if i != 2 {
			mustContain(t, c.get("/contact"), `data-action="generate_lead"`)
		}
		mustNotContain(t, c.get("/contact"), `data-action="generate_lead"`)
	}
	mustContain(t, a.get("/admin/inquiries/1"), "USD 200")
	mustContain(t, a.get("/admin/inquiries/3"), "垃圾询盘")
	link := url.Values{"csrf_token": {csrf}, "action": {"link"}, "contact": {"two@example.org"}, "label": {"Buyer2"}}
	mustStatus(t, a.postForm("/admin/clients/1", link), 303)
	mustContain(t, a.get("/admin/clients/1"), "Buyer2", "two@example.org", "one@example.org", "#2")
	mustStatus(t, a.get("/admin/customers"), 200)
	link.Set("action", "unlink")
	mustStatus(t, a.postForm("/admin/clients/1", link), 303)
	mustNotContain(t, a.get("/admin/clients/1"), "two@example.org")
	assign := url.Values{"csrf_token": {csrf}, "owner": {"1"}, "ids": {"1,3"}}
	mustStatus(t, a.postForm("/admin/assign", assign), 422)
	var count int
	if err := e.db.QueryRow("SELECT count(*) FROM inquiries WHERE agent_id IS NOT NULL OR mail_job_id IS NOT NULL").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	assign.Set("ids", "1,2")
	mustStatus(t, a.postForm("/admin/assign", assign), 303)
	mustStatus(t, a.get("/admin/receipts"), 200)
	mustStatus(t, a.postForm("/admin/receipts", url.Values{"csrf_token": {csrf}, "zh": {"已收到 {number}"}, "en": {"Hi {number}"}}), 303)
	q, err := services.CalculateQuote("Testing|3|0.10\nShipping|1|2.025")
	if err != nil || !strings.Contains(q, "Total: 2.33") {
		t.Fatal(q, err)
	}
	if _, err = services.CalculateQuote("A|1x2|3"); err == nil {
		t.Fatal("数值应拒绝非法字符")
	}
}

func TestWorkflowContent(t *testing.T) {
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/blocks")
	v := url.Values{"csrf_token": {csrf}, "lang": {"ar"}, "kind": {"faq"}, "title": {"FAQ sample"}, "slug": {"trade"}, "body": {"First\n---\nSecond"}, "published": {"1"}}
	mustStatus(t, a.postForm("/admin/blocks", v), 303)
	mustContain(t, e.client().get("/intl/ar/info/faq/trade"), `dir="rtl"`, "First", "Second")
	v.Set("body", "New text")
	mustStatus(t, a.postForm("/admin/blocks", v), 303)
	mustContain(t, a.get("/admin/history/block/1"), "First")
	mustStatus(t, a.postForm("/admin/history/block/1", url.Values{"csrf_token": {csrf}, "version": {"1"}}), 303)
	mustStatus(t, e.client().get("/intl/ar/info/faq/trade"), 404)
	mustContain(t, a.get("/admin/blocks?edit=1"), "First")
}

func TestWorkflowFactor(t *testing.T) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "wmcms", AccountName: "test@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLUGIN_FACTOR", "true")
	t.Setenv("TOTP_ACCOUNTS", "1="+key.Secret())
	t.Setenv("PLUGIN_ASSISTANT", "true")
	t.Setenv("PLUGIN_TRANSFER", "true")
	env := newTestEnv(t, false)
	a := env.client()
	page := a.get("/admin/login")
	mustContain(t, page, "动态验证码")
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	v := url.Values{"csrf_token": {csrfFrom(t, page)}, "email": {"admin@example.com"}, "password": {"admin12345"}, "otp": {code}}
	r := a.postForm("/admin/login", v)
	if r.Code == 401 {
		code, _ = totp.GenerateCode(key.Secret(), time.Now())
		v.Set("otp", code)
		r = a.postForm("/admin/login", v)
	}
	if r.Code != 302 && r.Code != 303 {
		t.Fatal(r.Code)
	}
	mustStatus(t, a.get("/admin/draft"), 200)
	mustStatus(t, a.get("/admin/transfer/999"), 404)
}
