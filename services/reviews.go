package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func (s *Products) ReviewTranslation(ctx context.Context, id, revision int64, reviewer string) error {
	r, e := s.db.ExecContext(ctx, `INSERT INTO translation_reviews(product_id,revision,reviewer) SELECT id,revision,? FROM products WHERE id=? AND revision=? AND en_name<>'' AND status='published' ON CONFLICT(product_id) DO UPDATE SET revision=excluded.revision,reviewer=excluded.reviewer`, reviewer, id, revision)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return ValidationErrors{"revision": "产品已更新或缺少英文名称，请重新检查"}
	}
	return nil
}
func (s *Products) ReviewStatus(ctx context.Context) (map[int64]string, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT product_id,CASE WHEN p.revision=r.revision THEN '已审核 · '||reviewer ELSE '原版本已变更，请复核' END FROM translation_reviews r JOIN products p ON p.id=r.product_id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var status string
		if e = rows.Scan(&id, &status); e != nil {
			return nil, e
		}
		out[id] = status
	}
	return out, rows.Err()
}

type Receipts struct{ ZH, EN string }

func (s *Inquiries) ReceiptTemplates(ctx context.Context, update *Receipts) (Receipts, error) {
	var r Receipts
	if update != nil {
		if len(update.ZH) > 8000 || len(update.EN) > 8000 || !strings.Contains(update.ZH, "{number}") || !strings.Contains(update.EN, "{number}") {
			return *update, ValidationErrors{"body": "两种语言均须包含 {number}，每份模板最多 8000 字节"}
		}
		_, e := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO receipt_templates(id,zh,en) VALUES(1,?,?)", update.ZH, update.EN)
		return *update, e
	}
	e := s.db.QueryRowContext(ctx, "SELECT zh,en FROM receipt_templates WHERE id=1").Scan(&r.ZH, &r.EN)
	if errors.Is(e, sql.ErrNoRows) {
		return r, nil
	}
	return r, e
}
