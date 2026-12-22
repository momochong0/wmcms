package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/momochong0/wmcms/models"
	"time"
)

// 修改之前保存完整快照，恢复时仍走产品校验，版本号只递增。
func saveRevision(ctx context.Context, tx *sql.Tx, id int64) error {
	p, e := productByID(ctx, tx, id)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return e
	}
	r, e := tx.ExecContext(ctx, "INSERT INTO product_versions(product_id,revision,snapshot) SELECT ?,?,? WHERE NOT EXISTS(SELECT 1 FROM product_trash WHERE product_id=?)", id, p.Revision, string(raw), id)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ValidationErrors{"id": "请先从回收站恢复产品"}
	}
	return nil
}

type ProductVersion struct {
	ProductID         int64
	Name, SKU, Status string
	Revision          int
	At                time.Time
}

func (s *Products) Versions(ctx context.Context, id int64) ([]ProductVersion, error) {
	q := `SELECT product_id,json_extract(snapshot,'$.Name'),json_extract(snapshot,'$.SKU'),json_extract(snapshot,'$.Status'),revision,created FROM product_versions WHERE product_id=? ORDER BY revision DESC`
	if id == 0 {
		q = `SELECT product_id,name,sku,status,revision,created FROM products JOIN product_trash ON products.id=product_id WHERE ?>=0 ORDER BY created DESC`
	}
	rows, e := s.db.QueryContext(ctx, q, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []ProductVersion
	for rows.Next() {
		var v ProductVersion
		var ts int64
		if e = rows.Scan(&v.ProductID, &v.Name, &v.SKU, &v.Status, &v.Revision, &ts); e != nil {
			return nil, e
		}
		v.At = time.Unix(ts, 0)
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Products) RestoreVersion(ctx context.Context, id int64, action string, revision int64) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	switch action {
	case "trash":
		if e = saveRevision(ctx, tx, id); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE products SET status='offline',revision=revision+1 WHERE id=?", id); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO product_trash(product_id) VALUES(?)", id)
	case "recover":
		var r sql.Result
		r, e = tx.ExecContext(ctx, "DELETE FROM product_trash WHERE product_id=?", id)
		if e != nil {
			return e
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, e = tx.ExecContext(ctx, "UPDATE products SET status='draft',revision=revision+1 WHERE id=?", id)
	case "restore":
		var raw string
		e = tx.QueryRowContext(ctx, "SELECT snapshot FROM product_versions WHERE product_id=? AND revision=?", id, revision).Scan(&raw)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrNotFound
		}
		if e != nil {
			return e
		}
		var p models.Product
		if e = json.Unmarshal([]byte(raw), &p); e != nil {
			return e
		}
		p.ID = id
		p.Status = "draft"
		_, e = saveProduct(ctx, tx, p)
	default:
		return ValidationErrors{"action": "请选择操作"}
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
