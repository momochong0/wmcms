package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

type Storefront struct {
	ID                int64
	Slug, Title, Lang string
	Published         bool
}
type Layout struct {
	SiteID            int64
	Slug, Title, Body string
	Published         bool
	Blocks            []Component
}
type Component struct{ Kind, Text, URL string }

func (s *Products) PrimaryStore(ctx context.Context) (Storefront, error) {
	var v Storefront
	e := s.db.QueryRowContext(ctx, "SELECT id,slug,title,lang,published FROM storefronts JOIN primary_store ON store_id=id").Scan(&v.ID, &v.Slug, &v.Title, &v.Lang, &v.Published)
	if errors.Is(e, sql.ErrNoRows) {
		return v, nil
	}
	return v, e
}
func (s *Products) SaveStore(ctx context.Context, f Storefront) error {
	if !slugPattern.MatchString(f.Slug) || !localePattern.MatchString(f.Lang) || strings.TrimSpace(f.Title) == "" || len(f.Title) > 160 {
		return ValidationErrors{"store": "请输入有效的站点短地址、标题及语言代码"}
	}
	current, e := s.PrimaryStore(ctx)
	if e != nil {
		return e
	}
	if current.ID != 0 {
		if current.Slug != f.Slug {
			return ValidationErrors{"store": "单租户模式只允许维护现有主站"}
		}
		_, e = s.db.ExecContext(ctx, "UPDATE storefronts SET title=?,lang=?,published=? WHERE id=(SELECT store_id FROM primary_store) AND slug=?", f.Title, f.Lang, f.Published, f.Slug)
		return e
	}
	_, e = s.db.ExecContext(ctx, "INSERT INTO storefronts(slug,title,lang,published) VALUES(?,?,?,?)", f.Slug, f.Title, f.Lang, f.Published)
	if e != nil && strings.Contains(e.Error(), "single store") {
		return ValidationErrors{"store": "主站已存在"}
	}
	return e
}
func (s *Products) Layouts(ctx context.Context, id int64) ([]Layout, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT site_id,slug,title,body,published FROM layouts WHERE site_id=? AND site_id=(SELECT store_id FROM primary_store) ORDER BY slug", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Layout
	for rows.Next() {
		var l Layout
		if e = rows.Scan(&l.SiteID, &l.Slug, &l.Title, &l.Body, &l.Published); e != nil {
			return nil, e
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
func (s *Products) SaveLayout(ctx context.Context, l Layout) error {
	if l.SiteID <= 0 || !slugPattern.MatchString(l.Slug) || strings.TrimSpace(l.Title) == "" || len(l.Title) > 240 || len(l.Body) > 100000 || json.Unmarshal([]byte(l.Body), &l.Blocks) != nil || len(l.Blocks) == 0 || len(l.Blocks) > 50 {
		return ValidationErrors{"layout": "请选择站点，填写标题、短地址及 1 到 50 个模块"}
	}
	for _, b := range l.Blocks {
		if strings.TrimSpace(b.Text) == "" {
			return ValidationErrors{"text": "请填写各模块的文字或替代文本"}
		}
		switch b.Kind {
		case "heading", "text":
		case "link", "image":
			u, e := url.Parse(b.URL)
			if e != nil || strings.Contains(b.URL, `\`) || !(u.Scheme == "https" && u.Host != "" || strings.HasPrefix(b.URL, "/") && !strings.HasPrefix(b.URL, "//")) {
				return ValidationErrors{"url": "链接或图片需使用站内路径或 HTTPS 地址"}
			}
		case "video":
			if n, e := strconv.Atoi(b.URL); e != nil || n < 1 {
				return ValidationErrors{"video": "请填写视频编号"}
			}
		default:
			return ValidationErrors{"block": "不支持的模块"}
		}
	}
	r, e := s.db.ExecContext(ctx, "INSERT INTO layouts(site_id,slug,title,body,published) SELECT id,?,?,?,? FROM storefronts WHERE id=? AND id=(SELECT store_id FROM primary_store) ON CONFLICT(site_id,slug) DO UPDATE SET title=excluded.title,body=excluded.body,published=excluded.published", l.Slug, l.Title, l.Body, l.Published, l.SiteID)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Products) StorePage(ctx context.Context, site, slug string) (Storefront, Layout, error) {
	var f Storefront
	var l Layout
	e := s.db.QueryRowContext(ctx, "SELECT f.id,f.title,f.slug,f.lang,l.slug,l.title,l.body FROM storefronts f JOIN layouts l ON f.id=l.site_id WHERE f.id=(SELECT store_id FROM primary_store) AND f.slug=? AND l.slug=? AND f.published AND l.published", site, slug).Scan(&f.ID, &f.Title, &f.Slug, &f.Lang, &l.Slug, &l.Title, &l.Body)
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	if e == nil {
		e = json.Unmarshal([]byte(l.Body), &l.Blocks)
	}
	return f, l, e
}
