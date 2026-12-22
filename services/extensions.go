package services

import (
	"context"
	"database/sql"
	"errors"
	"github.com/momochong0/wmcms/models"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func AttachmentType(b []byte) (string, error) {
	ext := map[string]string{"application/pdf": "pdf", "image/jpeg": "jpg", "image/png": "png"}[http.DetectContentType(b)]
	if len(b) > 5<<20 || ext == "" {
		return "", ValidationErrors{"file": "请上传 5 MB 以内的 PDF、JPG 或 PNG"}
	}
	return ext, nil
}
func ReadAttachment(f *multipart.FileHeader) ([]byte, error) {
	r, e := f.Open()
	if e != nil {
		return nil, e
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, (5<<20)+1))
	if e != nil {
		return nil, e
	}
	_, e = AttachmentType(b)
	return b, e
}
func (s *Inquiries) File(ctx context.Context, id, scope int64) ([]byte, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, "SELECT attachment FROM inquiries WHERE id=? AND (?=0 OR agent_id=?) AND attachment IS NOT NULL", id, scope, scope).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

type Document struct {
	ID, ProductID, Downloads int64
	Title, Label             string
}

func (s *Products) AddDocument(ctx context.Context, d Document, b []byte) error {
	ext, e := AttachmentType(b)
	if e != nil || ext != "pdf" || strings.TrimSpace(d.Title) == "" || len(d.Title) > 300 || len(d.Label) > 100 {
		return ValidationErrors{"file": "请填写标题并选择 5 MB 以内的 PDF"}
	}
	if d.ProductID != 0 {
		if _, e = s.Get(ctx, d.ProductID, false); e != nil {
			return ValidationErrors{"product": "产品不存在"}
		}
	}
	_, e = s.db.ExecContext(ctx, "INSERT INTO documents(title,label,product_id,content) VALUES(?,?,nullif(?,0),?)", d.Title, d.Label, d.ProductID, b)
	return e
}

const visibleDoc = "(product_id IS NULL OR product_id IN (SELECT id FROM products WHERE status='published'))"

func (s *Products) Documents(ctx context.Context, public bool, id int64) ([]Document, error) {
	q := "SELECT id,title,label,coalesce(product_id,0),downloads FROM documents WHERE (?=0 OR product_id=?)"
	if public {
		q += " AND " + visibleDoc
	}
	rows, e := s.db.QueryContext(ctx, q+" ORDER BY id DESC", id, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var d Document
		if e = rows.Scan(&d.ID, &d.Title, &d.Label, &d.ProductID, &d.Downloads); e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Products) Download(ctx context.Context, id int64) ([]byte, error) {
	var b []byte
	e := s.db.QueryRowContext(ctx, "UPDATE documents SET downloads=downloads+1 WHERE id=? AND "+visibleDoc+" RETURNING content", id).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, e
}
func (s *Products) RemoveDocument(ctx context.Context, id int64) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM documents WHERE id=?", id)
	return e
}

type Block struct {
	ID                            int64
	Kind, Lang, Slug, Title, Body string
	Published                     bool
}

var slugPattern = regexp.MustCompile("^[a-z][a-z0-9-]{0,99}$")

func (s *Products) SaveBlock(ctx context.Context, b Block) error {
	if !slugPattern.MatchString(b.Slug) || !slugPattern.MatchString(b.Kind) || !localePattern.MatchString(b.Lang) || strings.TrimSpace(b.Title) == "" || len(b.Title) > 300 || len(b.Body) > 80000 {
		return ValidationErrors{"block": "请检查栏目、语言、英文短地址和标题"}
	}
	_, e := s.db.ExecContext(ctx, `INSERT INTO content_blocks(kind,lang,slug,title,body,published) VALUES(?,?,?,?,?,?) ON CONFLICT(lang,kind,slug) DO UPDATE SET title=excluded.title,body=excluded.body,published=excluded.published`, b.Kind, b.Lang, b.Slug, b.Title, b.Body, b.Published)
	return e
}
func (s *Products) Blocks(ctx context.Context, lang, kind, slug, q string) ([]Block, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,kind,lang,slug,title,body,published FROM content_blocks WHERE (?='' OR (lang=? AND published=1)) AND (?='' OR kind=?) AND (?='' OR slug=?) AND instr(lower(title||body),lower(?))>0 ORDER BY id DESC`, lang, lang, kind, kind, slug, slug, q)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Block
	for rows.Next() {
		var b Block
		if e = rows.Scan(&b.ID, &b.Kind, &b.Lang, &b.Slug, &b.Title, &b.Body, &b.Published); e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (s *Products) CountEvent(ctx context.Context, event, subject string) error {
	_, e := s.db.ExecContext(ctx, `INSERT INTO trade_metrics(day,event,subject,n) VALUES(date('now'),?,?,1) ON CONFLICT(day,event,subject) DO UPDATE SET n=n+1`, event, subject)
	return e
}

func (m Metric) Rate() string {
	if m.Total == 0 || m.Group == "页面未找到" || m.Group == "加入询价篮" || m.Group == "产品浏览" || m.Group == "无结果搜索" || m.Group == "成功提交" {
		return "—"
	}
	return strconv.FormatFloat(100*float64(m.Won)/float64(m.Total), 'f', 1, 64) + "%"
}

type Metric struct {
	Group, Key string
	Total, Won int
}

func (s *Inquiries) Report(ctx context.Context, start, end string) ([]Metric, error) {
	for _, date := range []string{start, end} {
		if date != "" {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return nil, ValidationErrors{"date": "日期格式错误"}
			}
		}
	}
	if start != "" && end != "" && start > end {
		return nil, ValidationErrors{"date": "开始日期不能晚于结束日期"}
	}
	if start == "" {
		start = "0001-01-01"
	}
	if end == "" {
		end = "9999-12-31"
	}
	var out []Metric
	for _, v := range []struct{ label, query string }{{"日期", "date(created_at,'unixepoch')"}, {"设备", "json_extract(info,'$.Device')"}, {"来源域名", "json_extract(info,'$.Referrer')"}, {"首次跟进", "coalesce((SELECT CASE WHEN min(f.created_at)-inquiries.created_at<=3600 THEN '1小时内' WHEN min(f.created_at)-inquiries.created_at<=86400 THEN '24小时内' ELSE '超过24小时' END FROM followups f WHERE f.inquiry_id=inquiries.id HAVING count(*)>0),'未跟进')"}, {"推广媒介", "json_extract(info,'$.Medium')"}, {"推广词", "json_extract(info,'$.Term')"}, {"广告内容", "json_extract(info,'$.Content')"}, {"业务员", "(SELECT name FROM users WHERE id=inquiries.agent_id)"}, {"国家", "country"}, {"语言", "json_extract(info,'$.Language')"}, {"着陆页", "json_extract(info,'$.Landing')"}, {"渠道", "source||' / '||campaign"}, {"产品 SKU", "json_extract(j.value,'$.SKU')"}} {
		from := "inquiries"
		if v.label == "产品 SKU" {
			from += ",json_each(items) j"
		}
		rows, e := s.db.QueryContext(ctx, "SELECT coalesce("+v.query+",''),count(DISTINCT inquiries.id),count(DISTINCT CASE WHEN status='won' THEN inquiries.id END) FROM "+from+" WHERE status<>'spam' AND date(created_at,'unixepoch') BETWEEN ? AND ? GROUP BY 1 ORDER BY 2 DESC LIMIT 100", start, end)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			m := Metric{Group: v.label}
			if e = rows.Scan(&m.Key, &m.Total, &m.Won); e != nil {
				rows.Close()
				return nil, e
			}
			out = append(out, m)
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
	}
	rows, e := s.db.QueryContext(ctx, "SELECT event,subject,sum(n) FROM trade_metrics WHERE day BETWEEN ? AND ? GROUP BY 1,2 ORDER BY 3 DESC LIMIT 200", start, end)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var m Metric
		if e = rows.Scan(&m.Group, &m.Key, &m.Total); e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type Profile struct {
	Contacts           []ClientContact
	Email, Tags, Grade string
	Owner              int64
	History            []models.Inquiry
}

func (s *Inquiries) Profile(ctx context.Context, id int64, update *Profile) (Profile, error) {
	var p Profile
	i, e := s.Get(ctx, id)
	if e != nil {
		return p, e
	}
	e = s.db.QueryRowContext(ctx, "SELECT coalesce((SELECT principal FROM client_contacts WHERE email=?),?)", i.Email, i.Email).Scan(&p.Email)
	if e != nil {
		return p, e
	}
	i.Email = p.Email
	p.Contacts, e = s.contacts(ctx, p.Email)
	if e != nil {
		return p, e
	}
	if update != nil {
		if len(update.Grade) > 40 || len(update.Tags) > 400 {
			return p, ValidationErrors{"tags": "标签或等级过长"}
		}
		if update.Owner > 0 {
			var ok bool
			e = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND active=1 AND role IN ('admin','sales'))", update.Owner).Scan(&ok)
			if e != nil {
				return p, e
			}
			if !ok {
				return p, ValidationErrors{"owner": "负责人无效"}
			}
		}
		_, e = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO customer_profiles(email,tags,grade,owner) VALUES(?,?,?,nullif(?,0))", i.Email, update.Tags, update.Grade, update.Owner)
		if e != nil {
			return p, e
		}
	}
	e = s.db.QueryRowContext(ctx, "SELECT tags,grade,coalesce(owner,0) FROM customer_profiles WHERE email=?", i.Email).Scan(&p.Tags, &p.Grade, &p.Owner)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return p, e
	}
	rows, e := s.db.QueryContext(ctx, "SELECT i.id,i.name,i.status,i.message,i.created_at,i.email FROM inquiries i LEFT JOIN client_contacts a ON a.email=i.email WHERE coalesce(a.principal,i.email)=? COLLATE NOCASE AND i.status<>'spam' ORDER BY i.id DESC", i.Email)
	if e != nil {
		return p, e
	}
	defer rows.Close()
	for rows.Next() {
		var item models.Inquiry
		var ts int64
		if e = rows.Scan(&item.ID, &item.Name, &item.Status, &item.Message, &ts, &item.Email); e != nil {
			return p, e
		}
		item.CreatedAt = time.Unix(ts, 0)
		p.History = append(p.History, item)
	}
	return p, rows.Err()
}

type Quote struct {
	ID                     int64
	Terms, Currency, Lines string
	Created                time.Time
}

func (s *Inquiries) SaveQuote(ctx context.Context, id, scope int64, q Quote) error {
	if !regexp.MustCompile("^[A-Z]{3}$").MatchString(q.Currency) || strings.TrimSpace(q.Lines) == "" || len(q.Lines) > 10000 || len(q.Terms) > 2000 {
		return ValidationErrors{"quote": "请填写三位币种代码及报价明细"}
	}
	res, e := s.db.ExecContext(ctx, "INSERT INTO quotations(inquiry_id,created_at,terms,currency,lines) SELECT id,?,?,?,? FROM inquiries WHERE id=? AND (?=0 OR agent_id=?)", time.Now().Unix(), q.Terms, q.Currency, q.Lines, id, scope, scope)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Inquiries) Quotes(ctx context.Context, id, scope int64) ([]Quote, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT q.id,q.terms,q.currency,q.lines,q.created_at FROM quotations q JOIN inquiries i ON i.id=q.inquiry_id WHERE i.id=? AND (?=0 OR i.agent_id=?) ORDER BY q.id DESC", id, scope, scope)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Quote
	for rows.Next() {
		var q Quote
		var ts int64
		if e = rows.Scan(&q.ID, &q.Terms, &q.Currency, &q.Lines, &ts); e != nil {
			return nil, e
		}
		q.Created = time.Unix(ts, 0)
		out = append(out, q)
	}
	return out, rows.Err()
}
func (s *Products) ViewProduct(ctx context.Context, id int64) error {
	return s.CountEvent(ctx, "产品浏览", strconv.FormatInt(id, 10))
}

func (b Block) PublicURL() string {
	prefix := ""
	if b.Lang == "en" {
		prefix = "/en"
	} else if b.Lang != "zh" {
		prefix = "/intl/" + b.Lang
	}
	return prefix + "/info/" + b.Kind + "/" + b.Slug
}
