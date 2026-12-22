package site

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"github.com/momochong0/wmcms/plugins"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

// mediaFilePattern 限定媒体文件名为服务端生成的 32 位十六进制名 + 受支持的扩展名，
// 杜绝路径穿越与任意文件读取。
var mediaFilePattern = regexp.MustCompile(`^[a-f0-9]{32}\.(jpg|png|gif|webp)$`)

// baseURL 根据当前请求推断站点根地址（优先采用反向代理传入的 X-Forwarded-Proto）。
func baseURL(c *webman.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if p := strings.ToLower(strings.TrimSpace(c.Header("X-Forwarded-Proto"))); p == "http" || p == "https" {
		scheme = p
	}
	host := c.Host()
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

// ---------- RSS 2.0 ----------

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
}

// Feed 输出 RSS 2.0 订阅源（最近 20 篇已发布文章）。
func (h *Handler) Feed(c *webman.Context) error {
	ctx := c.Request.Context()
	site := h.render.Site(c)
	base := h.origin(c)

	list, err := h.articles.List(ctx, services.ArticleFilter{PublishedOnly: true, Page: 1, PerPage: 20, Sort: "newest"})
	if err != nil {
		return err
	}
	items := make([]rssItem, 0, len(list.Items))
	for _, a := range list.Items {
		link := base + "/article/" + a.Slug
		desc := a.Excerpt
		if desc == "" {
			desc = render.Excerpt(a.Body, 200)
		}
		pub := a.CreatedAt
		if a.PublishedAt != nil {
			pub = *a.PublishedAt
		}
		items = append(items, rssItem{
			Title:       a.Title,
			Link:        link,
			GUID:        link,
			Description: desc,
			PubDate:     pub.Format(time.RFC1123Z),
		})
	}
	feed := rssFeed{
		Version: "2.0",
		Channel: rssChannel{
			Title:         site["site_title"],
			Link:          base + "/",
			Description:   site["site_description"],
			Language:      "zh-CN",
			LastBuildDate: time.Now().Format(time.RFC1123Z),
			Items:         items,
		},
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(feed); err != nil {
		return err
	}
	return c.Blob(http.StatusOK, "application/xml; charset=utf-8", buf.Bytes())
}

// ---------- Sitemap ----------

// allPublished 逐页取出全部已发布文章（服务层单页上限 100）。
func (h *Handler) allPublished(ctx context.Context) ([]models.Article, error) {
	const perPage = 100
	var out []models.Article
	for page := 1; page <= 1000; page++ {
		list, err := h.articles.List(ctx, services.ArticleFilter{PublishedOnly: true, Page: page, PerPage: perPage, Sort: "newest"})
		if err != nil {
			return nil, err
		}
		out = append(out, list.Items...)
		if len(list.Items) == 0 || len(out) >= list.Total {
			break
		}
	}
	return out, nil
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

// Sitemap 输出包含首页、文章、分类、标签与独立页面的 XML 站点地图。
func (h *Handler) Sitemap(c *webman.Context) error {
	ctx := c.Request.Context()
	base := h.origin(c)

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")
	type entry struct{ path, date, freq, lang string }
	var pagesToIndex []entry
	groups := map[string]map[string]string{}
	localized := map[string][]services.LocalSEO{}
	if plugins.Active(c, "locales") {
		rows, e := h.products.SEO(ctx, "", false)
		if e != nil {
			return e
		}
		for _, row := range rows {
			localized[row.Path] = append(localized[row.Path], row)
		}
	}
	writeURL := func(loc, lastmod, freq string) {
		lang := "zh"
		if loc == "/en" || strings.HasPrefix(loc, "/en/") {
			lang = "en"
		} else if strings.HasPrefix(loc, "/intl/") {
			lang, _, _ = strings.Cut(strings.TrimPrefix(loc, "/intl/"), "/")
		}
		key := services.SEOBase(loc)
		if groups[key] == nil {
			groups[key] = map[string]string{}
		}
		groups[key][lang] = loc
		pagesToIndex = append(pagesToIndex, entry{loc, lastmod, freq, lang})
	}
	emit := func(loc, lastmod, freq string, links map[string]string) {
		if !strings.HasPrefix(loc, "http") {
			loc = base + loc
		}
		b.WriteString("  <url>\n    <loc>" + xmlEscape(loc) + "</loc>\n")
		if len(links) > 1 {
			var codes []string
			for code := range links {
				codes = append(codes, code)
			}
			sort.Strings(codes)
			for _, code := range codes {
				b.WriteString(`    <xhtml:link rel="alternate" hreflang="` + xmlEscape(code) + `" href="` + xmlEscape(base+links[code]) + `"/>` + "\n")
			}
		}
		if lastmod != "" {
			b.WriteString("    <lastmod>" + xmlEscape(lastmod) + "</lastmod>\n")
		}
		if freq != "" {
			b.WriteString("    <changefreq>" + xmlEscape(freq) + "</changefreq>\n")
		}
		b.WriteString("  </url>\n")
	}
	today := time.Now().Format("2006-01-02")
	writeURL("/", today, "daily")
	writeURL("/articles", today, "daily")
	writeURL("/products", today, "daily")
	writeURL("/en/products", today, "daily")
	writeURL("/contact", today, "weekly")
	writeURL("/en/contact", today, "weekly")
	if plugins.Active(c, "content") {
		writeURL("/en", today, "daily")
		writeURL("/en/articles", today, "daily")
		pages, e := h.products.BlockLinks(ctx)
		if e != nil {
			return e
		}
		for _, path := range pages {
			writeURL(path, "", "weekly")
		}
	}
	if plugins.Active(c, "documents") {
		writeURL("/downloads", today, "weekly")
		writeURL("/en/downloads", today, "weekly")
	}
	links, err := h.products.PublishedLinks(ctx)
	if err != nil {
		return err
	}
	paths, err := h.products.Paths(ctx)
	if err != nil {
		return err
	}
	var ids []int64
	for id := range links {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		path := "/products/" + strconv.FormatInt(id, 10)
		if paths[id] != "" {
			path = "/products/" + paths[id]
		}
		writeURL(path, "", "weekly")
		if links[id] {
			writeURL("/en"+path, "", "weekly")
		}
	}

	cats, err := h.categories.List(ctx)
	if err != nil {
		return err
	}
	for _, cat := range cats {
		writeURL("/category/"+cat.Slug, cat.UpdatedAt.Format("2006-01-02"), "weekly")
	}
	tags, err := h.tags.List(ctx)
	if err != nil {
		return err
	}
	for _, tag := range tags {
		writeURL("/tag/"+tag.Slug, "", "weekly")
	}
	pages, err := h.pages.ListPublished(ctx)
	if err != nil {
		return err
	}
	for _, p := range pages {
		writeURL("/page/"+p.Slug, p.UpdatedAt.Format("2006-01-02"), "monthly")
	}
	arts, err := h.allPublished(ctx)
	if err != nil {
		return err
	}
	for _, a := range arts {
		lastmod := a.UpdatedAt.Format("2006-01-02")
		writeURL("/article/"+a.Slug, lastmod, "monthly")
	}
	if plugins.Active(c, "studio") {
		f, e := h.products.PrimaryStore(ctx)
		if e != nil {
			return e
		}
		if f.Published {
			layouts, e := h.products.Layouts(ctx, f.ID)
			if e != nil {
				return e
			}
			for _, l := range layouts {
				if l.Published {
					loc := "/s/" + f.Slug + "/" + l.Slug
					groups[loc] = map[string]string{f.Lang: loc}
					pagesToIndex = append(pagesToIndex, entry{loc, "", "weekly", f.Lang})
				}
			}
		}
	}
	for _, v := range pagesToIndex {
		native := groups[services.SEOBase(v.path)]
		primary := services.PrimaryURL(native)
		links := services.SEOPaths(primary, native, localized[primary])
		emit(v.path, v.date, v.freq, links)
		if v.path == primary {
			seen := map[string]bool{}
			for _, m := range localized[primary] {
				loc := links[services.SEOCode(m.Lang)]
				if strings.Contains(loc, "?locale=") && !seen[loc] {
					emit(loc, "", v.freq, links)
					seen[loc] = true
				}
			}
		}
	}
	b.WriteString("</urlset>\n")
	return c.Blob(http.StatusOK, "application/xml; charset=utf-8", []byte(b.String()))
}

// Robots 输出 robots.txt，屏蔽后台与 API 路径并声明站点地图地址。
func (h *Handler) Robots(c *webman.Context) error {
	text := "User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /api/\n\nSitemap: " + h.origin(c) + "/sitemap.xml\n"
	return c.String(http.StatusOK, text)
}

// MediaFile 提供媒体库图片的访问（/media/{filename}）。
// 仅当文件名符合服务端生成规则且文件存在时才返回，并附带长期缓存头。
func (h *Handler) MediaFile(c *webman.Context) error {
	name := c.Param("filename")
	if !mediaFilePattern.MatchString(name) {
		return webman.NotFound("文件不存在")
	}
	full := h.media.Path(name)
	fi, err := os.Stat(full)
	if err != nil || !fi.Mode().IsRegular() {
		if err != nil && !errors.Is(err, os.ErrNotExist) && h.logger != nil {
			h.logger.Warnf("读取媒体文件失败 %s: %v", name, err)
		}
		return webman.NotFound("文件不存在")
	}
	c.WithHeader("Cache-Control", "public, max-age=604800")
	c.WithHeader("X-Content-Type-Options", "nosniff")
	if plugins.Active(c, "images") && c.Query("w") != "" {
		if b, e := plugins.Resize(full, c.QueryInt("w", 0), c.Query("crop") == "1"); e == nil {
			return c.Blob(200, "image/jpeg", b)
		}
	}
	return c.File(full)
}
