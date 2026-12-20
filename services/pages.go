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

// Pages 提供独立页面的增删改查。
type Pages struct {
	db *sql.DB
}

// NewPages 创建页面服务。
func NewPages(db *sql.DB) *Pages { return &Pages{db: db} }

// PageInput 是创建或更新页面时提交的数据。
type PageInput struct {
	Title     string
	Slug      string
	Body      string
	Status    string
	ShowInNav bool
	SortOrder int
}

const pageColumns = `id, title, slug, body, status, show_in_nav, sort_order, created_at, updated_at`

func scanPage(sc interface{ Scan(dest ...any) error }) (*models.Page, error) {
	var p models.Page
	var nav int
	var created, updated int64
	if err := sc.Scan(&p.ID, &p.Title, &p.Slug, &p.Body, &p.Status, &nav, &p.SortOrder, &created, &updated); err != nil {
		return nil, err
	}
	p.ShowInNav = nav == 1
	p.CreatedAt = timeFromUnix(created)
	p.UpdatedAt = timeFromUnix(updated)
	return &p, nil
}

func (s *Pages) query(ctx context.Context, suffix string, args ...any) ([]models.Page, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+pageColumns+` FROM pages `+suffix, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Page, 0)
	for rows.Next() {
		p, err := scanPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// List 返回全部页面（后台使用）。
func (s *Pages) List(ctx context.Context) ([]models.Page, error) {
	return s.query(ctx, `ORDER BY sort_order ASC, id ASC`)
}

// ListPublished 返回全部已发布页面。
func (s *Pages) ListPublished(ctx context.Context) ([]models.Page, error) {
	return s.query(ctx, `WHERE status = ? ORDER BY sort_order ASC, id ASC`, models.PageStatusPublished)
}

// ListNav 返回显示在导航栏中的已发布页面。
func (s *Pages) ListNav(ctx context.Context) ([]models.Page, error) {
	return s.query(ctx, `WHERE status = ? AND show_in_nav = 1 ORDER BY sort_order ASC, id ASC`, models.PageStatusPublished)
}

// GetByID 按 ID 查询页面。
func (s *Pages) GetByID(ctx context.Context, id int64) (*models.Page, error) {
	p, err := scanPage(s.db.QueryRowContext(ctx, `SELECT `+pageColumns+` FROM pages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// GetPublishedBySlug 按 slug 查询已发布页面。
func (s *Pages) GetPublishedBySlug(ctx context.Context, slug string) (*models.Page, error) {
	p, err := scanPage(s.db.QueryRowContext(ctx, `SELECT `+pageColumns+` FROM pages WHERE slug = ? AND status = ?`, slug, models.PageStatusPublished))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// Count 返回页面总数。
func (s *Pages) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pages`).Scan(&n)
	return n, err
}

func preparePage(ctx context.Context, q dbtx, existingID int64, in PageInput) (PageInput, ValidationErrors, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Status = strings.TrimSpace(in.Status)
	if in.Status == "" {
		in.Status = models.PageStatusDraft
	}
	v := validation.Make(
		map[string]any{"title": in.Title, "status": in.Status},
		validation.Rules{
			"title":  "required|string|max:200",
			"status": "in:" + models.PageStatusDraft + "," + models.PageStatusPublished,
		},
		validation.Labels(map[string]string{"title": "页面标题", "status": "页面状态"}),
		validation.Messages(map[string]string{
			"title.required": "页面标题不能为空",
			"title.max":      "标题不能超过 200 个字符",
			"status.in":      "未知的页面状态",
		}),
	)
	errs := v.Errors()
	base := models.Slugify(in.Slug)
	if base == "" {
		base = models.Slugify(in.Title)
	}
	if base == "" {
		base = models.HashSlug("page", in.Title)
	}
	slug, err := uniqueSlug(ctx, q, "pages", base, existingID)
	if err != nil {
		return in, nil, err
	}
	in.Slug = slug
	return in, errs, nil
}

// Create 创建页面。
func (s *Pages) Create(ctx context.Context, in PageInput) (*models.Page, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	prepared, verrs, err := preparePage(ctx, tx, 0, in)
	if err != nil {
		return nil, err
	}
	if verrs.HasErrors() {
		return nil, verrs
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO pages(title, slug, body, status, show_in_nav, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		prepared.Title, prepared.Slug, prepared.Body, prepared.Status, boolToInt(prepared.ShowInNav), prepared.SortOrder, now, now)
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

// Update 更新页面。
func (s *Pages) Update(ctx context.Context, id int64, in PageInput) (*models.Page, error) {
	if _, err := s.GetByID(ctx, id); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	prepared, verrs, err := preparePage(ctx, tx, id, in)
	if err != nil {
		return nil, err
	}
	if verrs.HasErrors() {
		return nil, verrs
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE pages SET title=?, slug=?, body=?, status=?, show_in_nav=?, sort_order=?, updated_at=? WHERE id=?`,
		prepared.Title, prepared.Slug, prepared.Body, prepared.Status, boolToInt(prepared.ShowInNav), prepared.SortOrder, time.Now().Unix(), id)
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

// Delete 删除页面。
func (s *Pages) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM pages WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
