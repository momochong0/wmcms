package render

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
	"net/url"
	"strings"
)

func languageSEO(c *webman.Context, d Data, lang string, words map[string]string) error {
	reg := webman.MustResolve[*plugins.Registry]()
	base := reg.PublicURL
	if base == "" {
		scheme := "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
		if p := strings.ToLower(c.Header("X-Forwarded-Proto")); p == "http" || p == "https" {
			scheme = p
		}
		base = scheme + "://" + c.Host()
	}
	p := webman.MustResolve[*services.Products]()
	ctx := c.Request.Context()
	path := c.Path()
	canonical, _ := d["Canonical"].(string)
	if canonical == "" {
		canonical = path
	}
	if !strings.HasPrefix(canonical, "/") {
		canonical = strings.TrimPrefix(canonical, base)
	}
	if !strings.HasPrefix(canonical, "/") {
		canonical = path
	}
	native := map[string]string{}
	origin := "zh"
	if en, _ := d["English"].(bool); en {
		origin = "en"
	}
	if f, ok := d["Store"].(services.Storefront); ok {
		origin = f.Lang
	}
	if b, ok := d["Block"].(services.Block); ok {
		origin = b.Lang
		var e error
		native, e = p.BlockAlternates(ctx, b)
		if e != nil {
			return e
		}
	}
	if a, _ := d["AlternateEN"].(string); a != "" {
		native["en"] = strings.TrimPrefix(a, base)
		if zh, _ := d["AlternateZH"].(string); zh != "" {
			native["zh"] = strings.TrimPrefix(zh, base)
		}
	}
	key := services.SEOBase(path)
	if key == "/contact" || key == "/downloads" || ((key == "/" || key == "/articles") && plugins.Active(c, "content")) {
		native["zh"] = key
		native["en"] = "/en" + key
		if key == "/" {
			native["en"] = "/en"
		}
	}
	native[origin] = canonical
	primary := services.PrimaryURL(native)
	lookup, _, _ := strings.Cut(primary, "?")
	var rows []services.LocalSEO
	if plugins.Active(c, "locales") {
		var e error
		rows, e = p.SEO(ctx, lookup, false)
		if e != nil {
			return e
		}
		if lookup != path {
			specific, e := p.SEO(ctx, path, false)
			if e != nil {
				return e
			}
			for _, v := range specific {
				if v.Lang == origin {
					rows = append(rows, v)
				}
			}
		}
	}
	links := services.SEOPaths(primary, native, rows)
	if lang == "" {
		lang = origin
	}
	code := services.SEOCode(lang)
	if loc := links[code]; loc != "" {
		canonical = loc
	} else if lang != origin {
		d["NoIndex"] = true
	}
	d["Canonical"] = base + canonical
	if len(links) > 1 {
		for k, v := range links {
			links[k] = base + v
		}
		d["LanguageLinks"] = links
	}
	for _, k := range []string{"PageTitle", "MetaDescription", "MetaKeywords"} {
		if text, ok := d[k].(string); ok && words[text] != "" {
			d[k] = words[text]
		}
	}
	for _, v := range rows {
		if services.SEOCode(v.Lang) == code {
			d["PageTitle"] = v.Title
			d["MetaDescription"] = v.Description
			d["MetaKeywords"] = v.Keywords
		}
	}
	if schema, ok := d["Schema"].(map[string]any); ok {
		schema["inLanguage"] = code
		schema["url"] = d["Canonical"]
		schema["description"] = d["MetaDescription"]
		if name, ok := schema["name"].(string); ok && words[name] != "" {
			schema["name"] = words[name]
		}
	}
	d["OGLanguage"] = strings.ReplaceAll(code, "-", "_")
	c.WithHeader("Content-Language", code)
	if c.Query("locale") != "" || len(words) > 0 {
		c.WithHeader("Cache-Control", "private, no-store")
	}
	return nil
}
func switchURL(c *webman.Context, lang string) string {
	q := c.Request.URL.Query()
	q.Set("locale", lang)
	return (&url.URL{Path: c.Path(), RawQuery: q.Encode()}).String()
}
