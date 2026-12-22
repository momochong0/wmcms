package feature_test

import (
	"context"
	"encoding/xml"
	"github.com/momochong0/wmcms/plugins"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestInternationalSEOAndMail(t *testing.T) {
	t.Setenv("APP_URL", "https://shop.example.org")
	t.Setenv("PLUGIN_RECEIPTS", "true")
	t.Setenv("MAIL_ENABLED", "false")
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	c := e.client()
	csrf := pageCSRF(t, a, "/admin/seo")
	post := func(path string, v url.Values, n int) {
		v.Set("csrf_token", csrf)
		mustStatus(t, a.postForm(path, v), n)
	}
	mustStatus(t, a.get("/admin/mail-copies"), 200)
	v := url.Values{"path": {"/contact"}, "lang": {"fr-CA"}, "title": {"Nous joindre"}, "description": {"Aide et devis"}, "keywords": {"devis"}}
	post("/admin/seo", v, 303)
	mustNotContain(t, c.get("/sitemap.xml"), "locale=fr-ca")
	v.Set("publish", "1")
	post("/admin/seo", v, 303)
	mustContain(t, a.get("/admin/seo"), "Nous joindre")
	sm := c.get("/sitemap.xml")
	mustContain(t, sm, "https://shop.example.org/contact?locale=fr-ca", `hreflang="fr-ca"`)
	var root struct{ XMLName xml.Name }
	if err := xml.Unmarshal(sm.Body.Bytes(), &root); err != nil {
		t.Fatal(err)
	}
	mustContain(t, c.get("/en/contact"), `hreflang="fr-ca"`)
	page := c.get("/contact?locale=fr-ca&utm_source=fair")
	mustContain(t, page, `rel="canonical" href="https://shop.example.org/contact?locale=fr-ca"`, "Nous joindre", "Aide et devis", `hreflang="x-default"`)
	token := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if len(token) != 2 {
		t.Fatal("咨询令牌不存在")
	}
	mustStatus(t, c.postForm("/contact", url.Values{"csrf_token": {csrfFrom(t, page)}, "token": {token[1]}, "email": {"buyer@example.org"}, "name": {"Client"}, "message": {"test"}}), 303)
	m := url.Values{"lang": {"fr"}, "kind": {"receipt"}, "subject": {"Merci {number}"}, "body": {"Votre demande {number}"}}
	post("/admin/mail-copies", m, 303)
	m.Set("kind", "team")
	m.Set("lang", "fr-ca")
	m.Set("subject", "Demande {number}")
	post("/admin/mail-copies", m, 303)
	m.Set("subject", "invalid\nsubject")
	post("/admin/mail-copies", m, 422)
	sent := map[string]string{}
	mailer := plugins.Mail{DB: e.db, Recipients: "team@example.org", Receipts: true, Deliver: func(_ context.Context, _ int64, to, subject, body string) error {
		sent[to] = subject + body
		return nil
	}}
	if err := mailer.Send(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent["buyer@example.org"], "Merci #1Votre demande #1") || !strings.Contains(sent["team@example.org"], "Demande #1") {
		t.Fatal(sent)
	}
	v.Set("action", "remove")
	post("/admin/seo", v, 303)
	mustNotContain(t, c.get("/sitemap.xml"), "locale=fr-ca")
}
