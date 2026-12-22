package services

import (
	"context"
	"github.com/momochong0/wmcms/models"
)

func (s *Products) ReviewProducts(ctx context.Context) ([]models.Product, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT id,"+productColumns+",revision"+catalogColumns+" FROM products WHERE status='published' ORDER BY id DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []models.Product
	for rows.Next() {
		p, e := scanProduct(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
func (s *Products) BlockLinks(ctx context.Context) ([]string, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT lang,kind,slug FROM content_blocks WHERE published=1 ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var links []string
	for rows.Next() {
		var b Block
		if e = rows.Scan(&b.Lang, &b.Kind, &b.Slug); e != nil {
			return nil, e
		}
		links = append(links, b.PublicURL())
	}
	return links, rows.Err()
}
