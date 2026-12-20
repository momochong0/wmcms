// Package inertia 提供 Inertia.js 协议的服务端适配：识别 X-Inertia 请求、
// 生成页面对象 JSON、处理资源版本冲突、部分刷新（Partial Reload）与首屏
// data-page 注入。它不依赖任何前端构建工具，可与 assets 清单解析出的版本配合使用。
package inertia

import (
	"encoding/json"
	"html"
	"net/http"
	"strings"
)

// Inertia 协议请求与响应头名称。
const (
	HeaderInertia          = "X-Inertia"
	HeaderVersion          = "X-Inertia-Version"
	HeaderPartialComponent = "X-Inertia-Partial-Component"
	HeaderPartialData      = "X-Inertia-Partial-Data"
	HeaderPartialExcept    = "X-Inertia-Partial-Except"
	HeaderLocation         = "X-Inertia-Location"
)

// Page 是一次 Inertia 响应的页面对象。
// 字段顺序与官方协议一致：component、props、url、version。
type Page struct {
	Component      string         `json:"component"`
	Props          map[string]any `json:"props"`
	URL            string         `json:"url"`
	Version        string         `json:"version,omitempty"`
	ClearHistory   bool           `json:"clearHistory,omitempty"`
	EncryptHistory bool           `json:"encryptHistory,omitempty"`
}

// Request 是从 HTTP 请求头解析出的 Inertia 协议信息。
type Request struct {
	// Inertia 表示请求携带 X-Inertia: true。
	Inertia bool
	// Method 是 HTTP 方法（为空时按 GET 处理版本冲突）。
	Method string
	// Version 是客户端持有的资源版本。
	Version string
	// PartialComponent/PartialData/PartialExcept 对应部分刷新请求头。
	PartialComponent string
	PartialData      []string
	PartialExcept    []string
}

// FromHTTP 解析请求头中的 Inertia 协议信息。
func FromHTTP(r *http.Request) Request {
	if r == nil {
		return Request{}
	}
	return Request{
		Inertia:          strings.EqualFold(strings.TrimSpace(r.Header.Get(HeaderInertia)), "true"),
		Method:           strings.ToUpper(strings.TrimSpace(r.Method)),
		Version:          strings.TrimSpace(r.Header.Get(HeaderVersion)),
		PartialComponent: strings.TrimSpace(r.Header.Get(HeaderPartialComponent)),
		PartialData:      parseHeaderList(r.Header.Get(HeaderPartialData)),
		PartialExcept:    parseHeaderList(r.Header.Get(HeaderPartialExcept)),
	}
}

// IsPartial 判断该请求是否为针对指定组件的部分刷新。
func (r Request) IsPartial(component string) bool {
	return component != "" && r.PartialComponent == component
}

// Outcome 是协议协商结果：普通 HTML、Inertia JSON 或版本冲突 409。
type Outcome struct {
	// JSON 为 true 时返回 page JSON；否则返回 HTML 首屏。
	JSON bool
	// Conflict 为 true 时返回 409，并在响应头 X-Inertia-Location 写入 Location。
	Conflict bool
	Location string
	Page     Page
}

// Negotiate 根据请求决定响应形式：
//   - 非 Inertia 请求：返回 HTML 页面对象（用于首屏注入）；
//   - GET 请求且资源版本不一致：返回 409 与 X-Inertia-Location；
//   - Inertia 请求：返回 JSON 页面对象，并按部分刷新头过滤 props。
func Negotiate(r Request, page Page, version string) Outcome {
	page = page.normalized()
	if !r.Inertia {
		return Outcome{Page: page}
	}
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	if method == http.MethodGet && version != "" && r.Version != version {
		return Outcome{Conflict: true, Location: page.URL, Page: page}
	}
	return Outcome{JSON: true, Page: page.Filter(r)}
}

// Filter 按部分刷新头过滤 props。
// 仅当 X-Inertia-Partial-Component 与页面组件同名时生效：
//   - PartialData 非空时只保留其中列出的 props；
//   - PartialExcept 非空时移除其中列出的 props。
func (p Page) Filter(r Request) Page {
	out := p.normalized()
	if !r.IsPartial(p.Component) {
		return out
	}
	props := make(map[string]any, len(out.Props))
	if len(r.PartialData) > 0 {
		for _, key := range r.PartialData {
			if val, ok := out.Props[key]; ok {
				props[key] = val
			}
		}
	} else {
		for key, val := range out.Props {
			props[key] = val
		}
	}
	for _, key := range r.PartialExcept {
		delete(props, key)
	}
	out.Props = props
	return out
}

// MarshalJSON 保证 props 始终序列化为对象（nil 时为 {} 而非 null）。
func (p Page) MarshalJSON() ([]byte, error) {
	type plain Page
	return json.Marshal(plain(p.normalized()))
}

func (p Page) normalized() Page {
	if p.Props == nil {
		p.Props = map[string]any{}
	}
	return p
}

// JSON 返回页面对象的 JSON 字节。
func (p Page) JSON() ([]byte, error) {
	return json.Marshal(p)
}

// Attr 返回可放入 HTML 属性的转义 JSON（用于 data-page）。
func (p Page) Attr() (string, error) {
	raw, err := p.JSON()
	if err != nil {
		return "", err
	}
	return html.EscapeString(string(raw)), nil
}

// RootHTML 返回首屏挂载节点 <div id="app" data-page="..."></div>。
func (p Page) RootHTML(rootID string) (string, error) {
	if rootID == "" {
		rootID = "app"
	}
	attr, err := p.Attr()
	if err != nil {
		return "", err
	}
	return `<div id="` + html.EscapeString(rootID) + `" data-page="` + attr + `"></div>`, nil
}

// InjectHTML 在完整 HTML 文档的 </body> 前注入 data-page 根节点；
// 若文档没有 </body> 则追加到末尾；若已包含同名 rootID 的节点则不做改动。
func (p Page) InjectHTML(document, rootID string) (string, error) {
	if rootID == "" {
		rootID = "app"
	}
	if strings.Contains(document, `id="`+html.EscapeString(rootID)+`"`) {
		return document, nil
	}
	root, err := p.RootHTML(rootID)
	if err != nil {
		return "", err
	}
	lower := strings.ToLower(document)
	if idx := strings.LastIndex(lower, "</body>"); idx >= 0 {
		return document[:idx] + root + "\n" + document[idx:], nil
	}
	if document != "" && !strings.HasSuffix(document, "\n") {
		document += "\n"
	}
	return document + root + "\n", nil
}

func parseHeaderList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
