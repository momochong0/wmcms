package render

import (
	"bytes"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
	"golang.org/x/net/html"
	"io"
	"strings"
)

// 仅替换可见文字与可访问性标签，跳过脚本、表单值和代码块。
func translateMarkup(markup string, dict map[string]string) string {
	var out bytes.Buffer
	t := html.NewTokenizer(strings.NewReader(markup))
	skip := ""
	for {
		kind := t.Next()
		if kind == html.ErrorToken {
			if t.Err() != io.EOF {
				return markup
			}
			break
		}
		raw := string(t.Raw())
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			node := t.Token()
			switch node.Data {
			case "textarea", "pre", "script", "style", "code", "option":
				skip = node.Data
			}
			changed := false
			for i, a := range node.Attr {
				switch a.Key {
				case "placeholder", "aria-label", "title", "alt":
					if v := dict[a.Val]; v != "" {
						node.Attr[i].Val = v
						changed = true
					}
				}
			}
			if changed {
				raw = node.String()
			}
		} else if kind == html.EndTagToken && skip != "" && t.Token().Data == skip {
			skip = ""
		} else if kind == html.TextToken && skip == "" {
			text := string(t.Text())
			s := strings.TrimSpace(text)
			if v := dict[s]; v != "" {
				raw = html.EscapeString(strings.Replace(text, s, v, 1))
			}
		}
		out.WriteString(raw)
	}
	return out.String()
}
func language(c *webman.Context, d Data) (string, map[string]string, error) {
	if !plugins.Active(c, "locales") {
		return "", nil, nil
	}
	p := webman.MustResolve[*services.Products]()
	ctx := c.Request.Context()
	langs, e := p.Languages(ctx)
	if e != nil {
		return "", nil, e
	}
	urls := map[string]string{}
	for _, k := range langs {
		urls[k] = switchURL(c, k)
	}
	d["Languages"] = urls
	d["DefaultURL"] = switchURL(c, "default")
	lang, _ := d["Locale"].(string)
	if lang == "" {
		stored := c.Session().String("store_language")
		if urls[stored] != "" && !strings.HasPrefix(c.Path(), "/en/") && c.Path() != "/en" {
			lang = stored
		}
	}
	if c.Request.Method == "GET" {
		if c.Query("locale") == "default" {
			lang = ""
			c.Session().Set("store_language", "")
		}
		for _, k := range langs {
			if c.Query("locale") == k {
				lang = k
				c.Session().Set("store_language", k)
			}
		}
	}
	d["Locale"] = lang
	d["RTL"] = (services.Block{Lang: lang}).RTL()
	words, e := p.Words(ctx, lang)
	return lang, words, e
}
