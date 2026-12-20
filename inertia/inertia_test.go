package inertia

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestFromHTTP(t *testing.T) {
	if got := FromHTTP(nil); got.Inertia || got.Method != "" || got.Version != "" || len(got.PartialData) != 0 || len(got.PartialExcept) != 0 {
		t.Fatalf("nil 请求 = %#v", got)
	}
	req := httptest.NewRequest(http.MethodGet, "/articles?sort=popular", nil)
	req.Header.Set(HeaderInertia, "TRUE")
	req.Header.Set(HeaderVersion, " v1 ")
	req.Header.Set(HeaderPartialComponent, " public/list ")
	req.Header.Set(HeaderPartialData, " Article, PageTitle,Article ,, ")
	req.Header.Set(HeaderPartialExcept, "Site,NavPages")
	got := FromHTTP(req)
	if !got.Inertia || got.Method != http.MethodGet || got.Version != "v1" {
		t.Fatalf("基础字段解析异常: %#v", got)
	}
	if got.PartialComponent != "public/list" {
		t.Fatalf("PartialComponent = %q", got.PartialComponent)
	}
	if !reflect.DeepEqual(got.PartialData, []string{"Article", "PageTitle"}) {
		t.Fatalf("PartialData = %#v", got.PartialData)
	}
	if !reflect.DeepEqual(got.PartialExcept, []string{"Site", "NavPages"}) {
		t.Fatalf("PartialExcept = %#v", got.PartialExcept)
	}

	// 普通请求不带 Inertia 标记。
	plain := httptest.NewRequest(http.MethodGet, "/", nil)
	if FromHTTP(plain).Inertia {
		t.Fatal("普通请求不应识别为 Inertia")
	}
}

func TestPageJSONAndAttribute(t *testing.T) {
	page := Page{
		Component: "public/list",
		Props: map[string]any{
			"title": "带\"引号\"与</script>以及&符号",
			"count": 2,
		},
		URL:     "/?q=a&b=1",
		Version: "abc123",
	}
	raw, err := page.JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("JSON 非法: %v (%s)", err, raw)
	}
	if decoded["component"] != "public/list" || decoded["url"] != "/?q=a&b=1" || decoded["version"] != "abc123" {
		t.Fatalf("页面对象字段异常: %#v", decoded)
	}
	props := decoded["props"].(map[string]any)
	if props["title"] != "带\"引号\"与</script>以及&符号" || props["count"].(float64) != 2 {
		t.Fatalf("props 异常: %#v", props)
	}

	// nil props 序列化为空对象。
	emptyRaw, err := (Page{Component: "empty", URL: "/"}).JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(emptyRaw), `"props":{}`) {
		t.Fatalf("nil props 应输出 {}: %s", emptyRaw)
	}

	// data-page 属性应转义引号，反转义后仍是同一份 JSON。
	attr, err := page.Attr()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(attr, `"`) {
		t.Fatalf("属性值中不应出现未转义引号: %s", attr)
	}
	var viaAttr map[string]any
	if err := json.Unmarshal([]byte(html.UnescapeString(attr)), &viaAttr); err != nil {
		t.Fatalf("属性反序列化失败: %v", err)
	}
	if viaAttr["component"] != "public/list" {
		t.Fatalf("属性内容异常: %#v", viaAttr)
	}
}

func TestFilterPartialReload(t *testing.T) {
	page := Page{
		Component: "public/article",
		Props: map[string]any{
			"Article":   map[string]any{"title": "标题"},
			"PageTitle": "标题",
			"Site":      map[string]any{"site_title": "wmcms"},
			"NavPages":  []any{},
			"CSRF":      "token",
		},
		URL:     "/article/demo",
		Version: "v1",
	}

	// PartialData 只保留列出的 props。
	got := page.Filter(Request{
		PartialComponent: "public/article",
		PartialData:      []string{"Article", "PageTitle", "NotExists"},
	})
	if len(got.Props) != 2 || got.Props["Article"] == nil || got.Props["PageTitle"] != "标题" {
		t.Fatalf("PartialData 过滤结果 = %#v", got.Props)
	}
	if _, ok := got.Props["Site"]; ok {
		t.Fatal("PartialData 未列出的 prop 不应返回")
	}

	// PartialExcept 排除列出的 props。
	got = page.Filter(Request{
		PartialComponent: "public/article",
		PartialExcept:    []string{"Site", "NavPages", "CSRF"},
	})
	if len(got.Props) != 2 || got.Props["Article"] == nil || got.Props["PageTitle"] != "标题" {
		t.Fatalf("PartialExcept 过滤结果 = %#v", got.Props)
	}

	// 两者同时存在时先取交集再排除。
	got = page.Filter(Request{
		PartialComponent: "public/article",
		PartialData:      []string{"Article", "PageTitle", "Site"},
		PartialExcept:    []string{"Site"},
	})
	if len(got.Props) != 2 {
		t.Fatalf("组合过滤结果 = %#v", got.Props)
	}
	if _, ok := got.Props["Site"]; ok {
		t.Fatal("PartialExcept 应移除 Site")
	}

	// 组件不匹配时返回完整 props。
	full := page.Filter(Request{
		PartialComponent: "admin/dashboard",
		PartialData:      []string{"Article"},
	})
	if len(full.Props) != len(page.Props) {
		t.Fatalf("组件不匹配不应过滤: %#v", full.Props)
	}

	// 无部分刷新头时返回完整 props。
	if len(page.Filter(Request{}).Props) != len(page.Props) {
		t.Fatal("普通请求不应过滤 props")
	}
}

func TestNegotiate(t *testing.T) {
	page := Page{
		Component: "public/list",
		Props: map[string]any{
			"Site":      "站点",
			"PageTitle": "首页",
		},
		URL:     "/",
		Version: "v2",
	}

	// 普通浏览器请求返回 HTML 模式。
	out := Negotiate(Request{}, page, "v2")
	if out.JSON || out.Conflict || out.Page.Component != "public/list" {
		t.Fatalf("普通请求协商结果异常: %+v", out)
	}

	// Inertia 请求且版本一致 -> JSON。
	out = Negotiate(Request{Inertia: true, Method: http.MethodGet, Version: "v2"}, page, "v2")
	if !out.JSON || out.Conflict {
		t.Fatalf("Inertia 请求应返回 JSON: %+v", out)
	}

	// 部分刷新在协商阶段一并过滤。
	out = Negotiate(Request{
		Inertia:          true,
		Method:           http.MethodGet,
		Version:          "v2",
		PartialComponent: "public/list",
		PartialData:      []string{"PageTitle"},
	}, page, "v2")
	if !out.JSON || len(out.Page.Props) != 1 || out.Page.Props["PageTitle"] != "首页" {
		t.Fatalf("部分刷新协商结果 = %+v", out)
	}

	// GET 版本不一致 -> 409 + X-Inertia-Location。
	out = Negotiate(Request{Inertia: true, Method: http.MethodGet, Version: "v1"}, page, "v2")
	if !out.Conflict || out.JSON || out.Location != "/" {
		t.Fatalf("版本冲突协商结果 = %+v", out)
	}
	// 客户端未带版本同样视为冲突。
	out = Negotiate(Request{Inertia: true, Method: http.MethodGet}, page, "v2")
	if !out.Conflict {
		t.Fatalf("缺少版本应视为冲突: %+v", out)
	}
	// 服务端版本为空时不做版本检查。
	out = Negotiate(Request{Inertia: true, Method: http.MethodGet, Version: "anything"}, page, "")
	if !out.JSON || out.Conflict {
		t.Fatalf("服务端无版本不应冲突: %+v", out)
	}

	// 非 GET 请求不执行版本 409，仍返回 JSON 页面。
	out = Negotiate(Request{Inertia: true, Method: http.MethodPost, Version: "v1"}, page, "v2")
	if out.Conflict || !out.JSON {
		t.Fatalf("POST 版本不一致不应 409: %+v", out)
	}
}

func TestInjectHTML(t *testing.T) {
	page := Page{
		Component: "public/list",
		Props:     map[string]any{"PageTitle": `带"引号"`},
		URL:       "/",
		Version:   "v1",
	}
	doc := "<!DOCTYPE html><html><body><main>内容</main></body></html>"
	out, err := page.InjectHTML(doc, "")
	if err != nil {
		t.Fatalf("InjectHTML: %v", err)
	}
	idx := strings.LastIndex(out, `</body>`)
	if idx < 0 {
		t.Fatalf("缺少 </body>: %s", out)
	}
	before := out[:idx]
	rootStart := strings.LastIndex(before, `<div id="app" data-page="`)
	if rootStart < 0 {
		t.Fatalf("未注入 data-page 根节点: %s", out)
	}
	attrStart := rootStart + len(`<div id="app" data-page="`)
	attrEnd := strings.Index(before[attrStart:], `"`)
	if attrEnd < 0 {
		t.Fatalf("data-page 属性未闭合: %s", out)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(html.UnescapeString(before[attrStart:attrStart+attrEnd])), &decoded); err != nil {
		t.Fatalf("data-page 不是合法 JSON: %v\n%s", err, before[attrStart:])
	}
	if decoded["component"] != "public/list" || decoded["url"] != "/" || decoded["version"] != "v1" {
		t.Fatalf("data-page 内容异常: %#v", decoded)
	}
	if !strings.HasPrefix(out, "<!DOCTYPE html>") || !strings.HasSuffix(out, "</body></html>") {
		t.Fatalf("注入不应破坏原文档结构: %s", out)
	}

	// 自定义根节点 ID。
	custom, err := page.InjectHTML(doc, "inertia-root")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(custom, `<div id="inertia-root" data-page="`) {
		t.Fatalf("自定义根节点未注入: %s", custom)
	}

	// 已包含同名根节点时不重复注入。
	docEnd := strings.LastIndex(doc, "</body>")
	existing := doc[:docEnd] + `<div id="app" data-page="{}"></div>` + doc[docEnd:]
	again, err := page.InjectHTML(existing, "")
	if err != nil {
		t.Fatal(err)
	}
	if again != existing {
		t.Fatalf("已有根节点不应重复注入:\n%s", again)
	}

	// 没有 </body> 时追加到末尾。
	fragment, err := page.InjectHTML("<main>片段</main>", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fragment, `data-page="`) {
		t.Fatalf("片段也应追加根节点: %s", fragment)
	}
}
