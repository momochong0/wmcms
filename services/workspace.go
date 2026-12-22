package services

import (
	"context"
	"github.com/momochong0/wmcms/models"
	"time"
)

// Workload 与列表使用相同的负责人范围，避免展示其他业务员的统计。
type Workload struct{ New, Today, Overdue, Quoted, Won int }

func (s *Inquiries) Workload(ctx context.Context, scope int64) (Workload, error) {
	var w Workload
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE status='new'),count(*) FILTER(WHERE status NOT IN ('lost','won','spam') AND date(due_at,'unixepoch','localtime')=date('now','localtime')),count(*) FILTER(WHERE status NOT IN ('lost','won','spam') AND due_at<unixepoch()),count(*) FILTER(WHERE status='quoted'),count(*) FILTER(WHERE status='won') FROM inquiries WHERE ?=0 OR agent_id=?`, scope, scope).Scan(&w.New, &w.Today, &w.Overdue, &w.Quoted, &w.Won)
	return w, err
}
func (s *Products) Compare(ctx context.Context, ids []int64, english bool) ([]models.Product, error) {
	var products []models.Product
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		if len(products) >= 4 {
			return nil, ValidationErrors{"compare": "请选择至多四款产品 / Choose up to four products"}
		}
		p, err := s.PublicDetail(ctx, id, english)
		if err != nil {
			return nil, err
		}
		products = append(products, p)
		seen[id] = true
	}
	return products, nil
}

// 从原产品拷贝草稿时重置短地址、规格编号与发布状态。
func (s *Products) CopyDraft(ctx context.Context, id int64, sku string) (int64, error) {
	p, err := s.Get(ctx, id, false)
	if err != nil {
		return 0, err
	}
	p.ID = 0
	p.SKU = sku
	p.Details.Slug = ""
	p.Details.Variants = ""
	p.Status = "draft"
	return s.Save(ctx, p)
}
func (s *Inquiries) DeliveryHistory(ctx context.Context, id int64) ([]Delivery, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT recipient,kind,sent_at FROM deliveries WHERE inquiry_id=? ORDER BY sent_at DESC", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Delivery
	for rows.Next() {
		var d Delivery
		var ts int64
		if e = rows.Scan(&d.To, &d.Kind, &ts); e != nil {
			return nil, e
		}
		d.At = time.Unix(ts, 0)
		out = append(out, d)
	}
	return out, rows.Err()
}

type Delivery struct {
	To, Kind string
	At       time.Time
}
