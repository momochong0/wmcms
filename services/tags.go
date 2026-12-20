package services

import (
	"context"
	"database/sql"
	"errors"

	"github.com/momochong0/wmcms/models"
)

// Tags 提供标签查询。标签在保存文章时按名称自动创建。
type Tags struct {
	db *sql.DB
}

// NewTags 创建标签服务。
func NewTags(db *sql.DB) *Tags { return &Tags{db: db} }

// List 返回全部标签及其关联文章数量。
func (s *Tags) List(ctx context.Context) ([]models.Tag, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.name, t.slug, COUNT(at.article_id), t.created_at
		 FROM tags t LEFT JOIN article_tags at ON at.tag_id = t.id
		 GROUP BY t.id ORDER BY t.name COLLATE NOCASE ASC, t.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Tag, 0)
	for rows.Next() {
		var t models.Tag
		var created int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.ArticleCount, &created); err != nil {
			return nil, err
		}
		t.CreatedAt = timeFromUnix(created)
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetBySlug 按 slug 查询标签。
func (s *Tags) GetBySlug(ctx context.Context, slug string) (*models.Tag, error) {
	var t models.Tag
	var created int64
	err := s.db.QueryRowContext(ctx,
		`SELECT t.id, t.name, t.slug,
		        (SELECT COUNT(*) FROM article_tags at WHERE at.tag_id = t.id), t.created_at
		 FROM tags t WHERE t.slug = ?`, slug).
		Scan(&t.ID, &t.Name, &t.Slug, &t.ArticleCount, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.CreatedAt = timeFromUnix(created)
	return &t, nil
}

// Count 返回标签总数。
func (s *Tags) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tags`).Scan(&n)
	return n, err
}
