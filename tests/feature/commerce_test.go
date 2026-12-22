package feature_test

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/plugins"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommerceControl(t *testing.T) {
	env := newTestEnv(t, false)
	a := env.login("admin@example.com", "admin12345")
	ed := env.login("editor@example.com", "editor12345")
	c := env.client()
	csrf := pageCSRF(t, a, "/admin/access")
	post := func(path string, v url.Values, n int) {
		v.Set("csrf_token", csrf)
		mustStatus(t, a.postForm(path, v), n)
	}
	mustStatus(t, ed.get("/admin/access"), 403)
	post("/admin/access", url.Values{"name": {"只看产品"}, "base": {"editor"}, "grant": {"products"}}, 303)
	post("/admin/access", url.Values{"user": {"2"}, "policy": {"1"}}, 303)
	mustStatus(t, ed.get("/admin/articles"), 403)
	mustStatus(t, ed.get("/admin/products"), 200)
	mustStatus(t, ed.postForm("/admin/products", url.Values{"csrf_token": {pageCSRF(t, ed, "/admin/products")}}), 403)
	post("/admin/access", url.Values{"user": {"2"}, "policy": {"0"}}, 303)
	mustStatus(t, ed.get("/admin/articles"), 200)
	for _, act := range []string{"disable", "enable", "reset"} {
		post("/admin/plugins", url.Values{"name": {"documents"}, "action": {act}}, 303)
		code := 200
		if act == "disable" {
			code = 404
		}
		mustStatus(t, c.get("/downloads"), code)
		mustStatus(t, a.get("/admin/documents"), code)
	}
	post("/admin/plugins", url.Values{"name": {"factor"}, "action": {"disable"}}, 422)
	pack := url.Values{"kind": {"package"}, "manifest": {`{"Name":"notice","Version":1,"Text":"Fair2027","Link":"/contact"}`}}
	post("/admin/plugins", pack, 303)
	post("/admin/plugins", pack, 422)
	post("/admin/plugins", url.Values{"kind": {"package"}, "action": {"on"}, "name": {"notice"}}, 303)
	mustContain(t, c.get("/"), "Fair2027")
	pack.Set("manifest", `{"Name":"notice","Version":2,"Text":"NextFair","Link":"/contact"}`)
	post("/admin/plugins", pack, 303)
	mustContain(t, c.get("/"), "NextFair")
	mustStatus(t, a.get("/admin/locales"), 200)
	post("/admin/locales", url.Values{"lang": {"fr"}, "source": {"联系我们"}, "target": {"Contactez-nous"}}, 303)
	mustContain(t, c.get("/contact?locale=fr"), "Contactez-nous", `lang="fr"`)
	mustContain(t, c.get("/products"), "Contactez-nous")
	mustNotContain(t, c.get("/?locale=default"), "Contactez-nous")
	mustStatus(t, a.get("/admin/studio"), 200)
	post("/admin/studio", url.Values{"action": {"site"}, "slug": {"north"}, "title": {"North"}, "lang": {"ar"}, "publish": {"1"}}, 303)
	mustNotContain(t, a.get("/admin/studio"), "新建站点")
	mustStatus(t, a.get("/admin/studio?site=2"), 404)
	post("/admin/studio", url.Values{"action": {"site"}, "slug": {"south"}, "title": {"South"}, "lang": {"zh"}}, 422)
	p := url.Values{"slug": {"home"}, "title": {"North"}, "body": {`[{"Kind":"heading","Text":"title-north"}]`}}
	post("/admin/studio", p, 303)
	mustStatus(t, c.get("/s/north"), 404)
	p.Set("publish", "1")
	post("/admin/studio", p, 303)
	mustContain(t, c.get("/s/north"), "title-north", `dir="rtl"`)
	mustStatus(t, c.get("/s/south"), 404)
}
func TestCommerceERP(t *testing.T) {
	t.Setenv("PLUGIN_TRANSFER", "true")
	e := newTestEnv(t, false)
	a := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/erp")
	mustStatus(t, a.postForm("/admin/products", url.Values{"csrf_token": {csrf}, "name": {"电机"}, "model": {"AZ"}, "moq": {"1"}, "sku": {"ABC"}, "units": {"pcs"}, "status": {"published"}}), 303)
	sent := make(chan string, 1)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "push") {
			sent <- string(b)
			w.WriteHeader(204)
			return
		}
		io.WriteString(w, `{"Inventory":[{"SKU":"ABC","Price":"1.25","Stock":20,"Currency":"USD","Updated":10}],"Orders":[{"Number":"PO01","SKU":"ABC","Quantity":2,"Status":"paid","Updated":11}]}`)
	}))
	defer srv.Close()
	s := webman.MustResolve[*plugins.Integrations]()
	s.SyncURL = srv.URL
	s.Transport = srv.Client().Transport
	for _, action := range []string{"pull", "pull", "push"} {
		mustStatus(t, a.postForm("/admin/erp", url.Values{"csrf_token": {csrf}, "action": {action}}), 303)
	}
	if msg := <-sent; !strings.Contains(msg, "PO01") || !strings.Contains(msg, "1.25") {
		t.Fatal(msg)
	}
	mustContain(t, a.get("/admin/erp"), "PO01", "1.25", "库存 20")
	mustStatus(t, a.postForm("/admin/erp", url.Values{"csrf_token": {csrf}, "action": {"save"}, "data": {`{"Inventory":[{"SKU":"ABC","Price":"5","Currency":"USD","Stock":5,"Updated":12}],"Orders":[{"Number":"Bad"}]}`}}), 422)
	mustContain(t, a.get("/admin/erp"), "库存 20")
	var rev int
	if err := e.db.QueryRow("SELECT revision FROM products").Scan(&rev); err != nil || rev != 2 {
		t.Fatal(rev, err)
	}
}
func TestCommerceVideos(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("未安装 FFmpeg")
	}
	t.Setenv("VIDEO_FFMPEG", filepath.ToSlash(ff))
	env := newTestEnv(t, false)
	a := env.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, a, "/admin/videos")
	file := filepath.Join(t.TempDir(), "input.mp4")
	if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=blue:s=320x240:d=0.2", "-c:v", "libx264", file).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	v := url.Values{"csrf_token": {csrf}, "title": {"展会"}}
	mustStatus(t, a.postMultipart("/admin/videos", v, uploadFile{"file", "demo.mp4", data}), 303)
	mustContain(t, a.get("/admin/videos"), "展会")
	c := env.client()
	mustStatus(t, c.get("/videos/1"), 404)
	v.Set("id", "1")
	v.Set("publish", "1")
	mustStatus(t, a.postForm("/admin/videos", v), 303)
	mustContain(t, c.get("/videos/1"), "ftyp")
	v.Set("publish", "0")
	mustStatus(t, a.postForm("/admin/videos", v), 303)
	mustStatus(t, c.get("/videos/1"), 404)
}
func TestCommerceBrowser(t *testing.T) {
	script := os.Getenv("WMCMS_BROWSER_TEST")
	if script == "" {
		t.Skip("可选浏览器测试")
	}
	e := newTestEnv(t, false)
	s := httptest.NewServer(e.app)
	defer s.Close()
	out, err := exec.Command("node", script, s.URL).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	t.Log(string(out))
}
