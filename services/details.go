package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/momochong0/wmcms/models"
	"slices"
	"strconv"
	"strings"
)

func saveDetails(ctx context.Context, tx *sql.Tx, id int64, p models.Product) error {
	p.Details.EnParams = strings.TrimSpace(strings.ReplaceAll(p.Details.EnParams, "\r\n", "\n"))
	data, err := json.Marshal(p.Details)
	if err != nil {
		return err
	}
	if len(data) > 40000 {
		return ValidationErrors{"details": "扩展字段总长度超限"}
	}
	slug := p.Details.Slug
	if slug != "" {
		if !slugPattern.MatchString(slug) {
			return ValidationErrors{"slug": "请使用小写字母开头的短地址，支持数字和连字符"}
		}
		var owner int64
		err = tx.QueryRowContext(ctx, "INSERT INTO product_paths(slug,product_id) VALUES(?,?) ON CONFLICT(slug) DO UPDATE SET slug=excluded.slug RETURNING product_id", slug, id).Scan(&owner)
		if err != nil {
			return err
		}
		if owner != id {
			return ValidationErrors{"slug": "此地址或历史地址已由其他产品使用"}
		}
	}
	seen := map[string]bool{}
	codes := map[string]bool{}
	for row := range strings.SplitSeq(p.Details.Variants, "\n") {
		row = strings.TrimSpace(row)
		if row == "" {
			continue
		}
		v := strings.Split(row, "|")
		if (len(v) != 5 && len(v) != 6) || v[0] == "" || !slices.Contains(p.Specifications(), v[0]) || strings.TrimSpace(v[1]) == "" || seen[v[0]] || codes[v[1]] {
			return ValidationErrors{"variants": "请核对独立规格名称、唯一 SKU 及五列格式"}
		}
		if len(v) == 6 && (v[5] == "" || !slices.Contains(strings.FieldsFunc(p.Gallery, func(r rune) bool { return strings.ContainsRune(",， \n\r", r) }), v[5])) {
			return ValidationErrors{"variants": "第六列图片编号须在产品相册中"}
		}
		seen[v[0]] = true
		codes[v[1]] = true
		moq, e := strconv.Atoi(v[2])
		if e != nil || moq < 1 || moq > 1000000 {
			return ValidationErrors{"variants": "规格起订量应为 1 至 1000000"}
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE products SET details=? WHERE id=?", string(data), id)
	return err
}
func (s *Products) ResolveKey(ctx context.Context, key string) (int64, error) {
	id, e := strconv.ParseInt(key, 10, 64)
	if e == nil {
		return id, nil
	}
	e = s.db.QueryRowContext(ctx, "SELECT product_id FROM product_paths WHERE slug=?", key).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return 0, nil
	}
	return id, e
}
func (s *Products) Paths(ctx context.Context) (map[int64]string, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT id,json_extract(details,'$.Slug') FROM products WHERE status='published' AND json_extract(details,'$.Slug')<>''")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	m := map[int64]string{}
	for rows.Next() {
		var id int64
		var key string
		if e = rows.Scan(&id, &key); e != nil {
			return nil, e
		}
		m[id] = key
	}
	return m, rows.Err()
}
