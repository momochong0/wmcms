package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/validation"
)

// Categories 提供文章分类的增删改查。
type Categories struct {
	db *sql.DB
}

// NewCategories 创建分类服务。
func NewCategories(db *sql.DB) *Categories { return &Categories{db: db} }

// CategoryInput 是创建或更新分类时提交的数据。
type CategoryInput struct {
	Name        string
	Slug        string
	Description string
	SortOrder   int
}

const categorySelect = `SELECT c.id, c.name, c.slug, c.description, c.sort_order,
	(SELECT COUNT(*) FROM articles a WHERE a.category_id = c.id), c.created_at, c.updated_at
	FROM categories c`

func scanCategory(sc interface{ Scan(dest ...any) error }) (*models.Category, error) {
	var c models.Category
	var created, updated int64
	if err := sc.Scan(&c.ID, &c.Name, &c.Slug, &c.Description, &c.SortOrder, &c.ArticleCount, &created, &updated); err != nil {
		return nil, err
	}
	c.CreatedAt = timeFromUnix(created)
	c.UpdatedAt = timeFromUnix(updated)
	return &c, nil
}

// List 返回全部分类（按排序值、ID 升序），并附带文章数量。
func (s *Categories) List(ctx context.Context) ([]models.Category, error) {
	rows, err := s.db.QueryContext(ctx, categorySelect+` ORDER BY c.sort_order ASC, c.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Category, 0)
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// GetByID 按 ID 查询分类。
func (s *Categories) GetByID(ctx context.Context, id int64) (*models.Category, error) {
	c, err := scanCategory(s.db.QueryRowContext(ctx, categorySelect+` WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// GetBySlug 按 slug 查询分类。
func (s *Categories) GetBySlug(ctx context.Context, slug string) (*models.Category, error) {
	c, err := scanCategory(s.db.QueryRowContext(ctx, categorySelect+` WHERE c.slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// Count 返回分类总数。
func (s *Categories) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories`).Scan(&n)
	return n, err
}

func prepareCategory(ctx context.Context, q dbtx, existingID int64, in CategoryInput) (CategoryInput, ValidationErrors, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	v := validation.Make(
		map[string]any{"name": in.Name, "description": in.Description},
		validation.Rules{
			"name":        "required|string|max:80",
			"description": "string|max:500",
		},
		validation.Labels(map[string]string{"name": "分类名称", "description": "分类描述"}),
		validation.Messages(map[string]string{
			"name.required":   "分类名称不能为空",
			"name.max":        "分类名称不能超过 80 个字符",
			"description.max": "分类描述不能超过 500 个字符",
		}),
	)
	errs := v.Errors()
	base := models.Slugify(in.Slug)
	if base == "" {
		base = models.Slugify(in.Name)
	}
	if base == "" {
		base = models.HashSlug("category", in.Name)
	}
	slug, err := uniqueSlug(ctx, q, "categories", base, existingID)
	if err != nil {
		return in, nil, err
	}
	in.Slug = slug
	return in, errs, nil
}

// Create 创建分类。
func (s *Categories) Create(ctx context.Context, in CategoryInput) (*models.Category, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	prepared, verrs, err := prepareCategory(ctx, tx, 0, in)
	if err != nil {
		return nil, err
	}
	if verrs.HasErrors() {
		return nil, verrs
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO categories(name, slug, description, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?)`,
		prepared.Name, prepared.Slug, prepared.Description, prepared.SortOrder, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetByID(ctx, id)
}

// Update 更新分类。
func (s *Categories) Update(ctx context.Context, id int64, in CategoryInput) (*models.Category, error) {
	if _, err := s.GetByID(ctx, id); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	prepared, verrs, err := prepareCategory(ctx, tx, id, in)
	if err != nil {
		return nil, err
	}
	if verrs.HasErrors() {
		return nil, verrs
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE categories SET name=?, slug=?, description=?, sort_order=?, updated_at=? WHERE id=?`,
		prepared.Name, prepared.Slug, prepared.Description, prepared.SortOrder, time.Now().Unix(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetByID(ctx, id)
}

// Delete 删除分类；其下文章的分类会被置空（外键 ON DELETE SET NULL）。
func (s *Categories) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM categories WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
