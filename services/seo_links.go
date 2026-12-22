package services

import (
	"net/url"
	"sort"
	"strings"
)

// 原生语言版本优先。词典扩展仅索引明确发布的页面，避免全站生成空翻译。
func SEOURL(base, lang string) string {
	u, e := url.Parse(base)
	if e != nil {
		return base
	}
	q := u.Query()
	q.Set("locale", lang)
	u.RawQuery = q.Encode()
	return u.String()
}
func SEOCode(lang string) string {
	if lang == "zh" || lang == "zh-cn" {
		return "zh-CN"
	}
	return lang
}
func SEOPaths(primary string, native map[string]string, rows []LocalSEO) map[string]string {
	links := map[string]string{}
	for key, loc := range native {
		links[SEOCode(key)] = loc
	}
	for _, v := range rows {
		code := SEOCode(v.Lang)
		if links[code] == "" {
			links[code] = SEOURL(primary, v.Lang)
		}
	}
	if len(links) > 1 {
		links["x-default"] = primary
	}
	return links
}
func SEOBase(loc string) string {
	if loc == "/en" {
		return "/"
	}
	if strings.HasPrefix(loc, "/en/") {
		return strings.TrimPrefix(loc, "/en")
	}
	if strings.HasPrefix(loc, "/intl/") {
		_, path, ok := strings.Cut(strings.TrimPrefix(loc, "/intl/"), "/")
		if ok {
			return "/" + path
		}
	}
	return loc
}
func PrimaryURL(native map[string]string) string {
	if native["zh"] != "" {
		return native["zh"]
	}
	if native["en"] != "" {
		return native["en"]
	}
	var keys []string
	for k := range native {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return native[keys[0]]
	}
	return ""
}
