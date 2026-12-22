package services

import (
	"context"
	"errors"
	"fmt"
	"github.com/momochong0/wmcms/models"
	"strconv"
	"strings"
)

func (s *Products) Import(ctx context.Context, list []models.Product, preview bool) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for n, p := range list {
		p.ID = 0
		_, e = saveProduct(ctx, tx, p)
		if e != nil {
			var v ValidationErrors
			if errors.As(e, &v) {
				return ValidationErrors{"csv": fmt.Sprintf("第 %d 行：%v", n+2, v)}
			}
			return e
		}
	}
	if preview {
		return nil
	}
	return tx.Commit()
}
func (s *Products) BatchStatus(ctx context.Context, ids, status string) error {
	if (models.Product{Status: status}).StatusText() == "" {
		return ValidationErrors{"status": "状态无效"}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, v := range strings.Split(ids, ",") {
		id, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if e != nil || id < 1 {
			return ValidationErrors{"ids": "请检查产品编号"}
		}
		if e = saveRevision(ctx, tx, id); errors.Is(e, ErrNotFound) {
			return ValidationErrors{"ids": "产品不存在：" + v}
		} else if e != nil {
			return e
		}
		res, e := tx.ExecContext(ctx, "UPDATE products SET status=?,revision=revision+1 WHERE id=?", status, id)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ValidationErrors{"ids": "产品不存在：" + v}
		}
	}
	return tx.Commit()
}
