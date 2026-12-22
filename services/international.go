package services

import (
	"context"
	"net/url"
	"path"
	"strings"
)

// 页面独立维护搜索摘要。仅发布的本地化记录参与搜索引擎索引。
type LocalSEO struct {
	Path, Lang, Title, Description, Keywords string
	Published                                bool
}

func (s *Products) SaveSEO(ctx context.Context, m LocalSEO, remove bool) error {
	u, e := url.Parse(m.Path)
	if e != nil || u.Path != m.Path || !strings.HasPrefix(m.Path, "/") || path.Clean(m.Path) != m.Path || strings.ContainsAny(m.Path, "?# "+string(rune(92))) || len(m.Path) > 512 || !localePattern.MatchString(m.Lang) {
		return ValidationErrors{"path": "请填写不含域名和查询参数的有效页面路径及语言代码"}
	}
	if remove {
		_, e = s.db.ExecContext(ctx, "DELETE FROM local_seo WHERE path=? AND lang=?", m.Path, m.Lang)
		return e
	}
	if strings.TrimSpace(m.Title) == "" || strings.TrimSpace(m.Description) == "" || len(m.Title) > 500 || len(m.Description) > 2000 || len(m.Keywords) > 500 {
		return ValidationErrors{"title": "请填写标题、描述并检查长度"}
	}
	_, e = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO local_seo(path,lang,title,description,keywords,published) VALUES(?,?,?,?,?,?)", m.Path, m.Lang, m.Title, m.Description, m.Keywords, m.Published)
	return e
}
func (s *Products) SEO(ctx context.Context, page string, admin bool) ([]LocalSEO, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT path,lang,title,description,keywords,published FROM local_seo WHERE (? OR published) AND (?='' OR path=?) ORDER BY path,lang", admin, page, page)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []LocalSEO
	for rows.Next() {
		var m LocalSEO
		if e = rows.Scan(&m.Path, &m.Lang, &m.Title, &m.Description, &m.Keywords, &m.Published); e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func (s *Products) BlockAlternates(ctx context.Context, b Block) (map[string]string, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT lang FROM content_blocks WHERE kind=? AND slug=? AND published ORDER BY lang", b.Kind, b.Slug)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		if e = rows.Scan(&b.Lang); e != nil {
			return nil, e
		}
		out[b.Lang] = b.PublicURL()
	}
	return out, rows.Err()
}

type MailCopy struct{ Kind, Lang, Subject, Body string }

func (s *Inquiries) MailCopies(ctx context.Context) ([]MailCopy, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT kind,lang,subject,body FROM mail_copy ORDER BY kind,lang")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []MailCopy
	for rows.Next() {
		var v MailCopy
		if e = rows.Scan(&v.Kind, &v.Lang, &v.Subject, &v.Body); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Inquiries) SaveMailCopy(ctx context.Context, m MailCopy, remove bool) error {
	if (m.Kind != "team" && m.Kind != "receipt") || !localePattern.MatchString(m.Lang) {
		return ValidationErrors{"lang": "请检查邮件类型和语言代码"}
	}
	if remove {
		_, e := s.db.ExecContext(ctx, "DELETE FROM mail_copy WHERE kind=? AND lang=?", m.Kind, m.Lang)
		return e
	}
	if strings.TrimSpace(m.Subject) == "" || len(m.Subject) > 240 || strings.ContainsAny(m.Subject, "\r\n") || !strings.Contains(m.Body, "{number}") || len(m.Body) > 8000 {
		return ValidationErrors{"body": "主题应为单行且最多 240 字节，正文须包含 {number} 且最多 8000 字节"}
	}
	_, e := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO mail_copy(kind,lang,subject,body) VALUES(?,?,?,?)", m.Kind, m.Lang, m.Subject, m.Body)
	return e
}
