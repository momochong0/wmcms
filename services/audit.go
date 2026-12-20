package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/momochong0/wmcms/database/orm"
	"github.com/momochong0/wmcms/models"
)

// AuditEntry 是写入审计日志的输入。
type AuditEntry struct {
	UserID      *int64
	UserName    string
	Action      string
	Description string
	SubjectType string
	SubjectID   *int64
	IP          string
	UserAgent   string
}

// AuditFilter 是审计日志列表的筛选条件。
type AuditFilter struct {
	UserID  int64
	Action  string
	Query   string
	Page    int
	PerPage int
}

// AuditList 是分页后的审计日志列表。
type AuditList struct {
	Items   []models.AuditLog
	Total   int
	Page    int
	PerPage int
}

// Audit 提供后台操作审计日志的写入、查询与清理（基于 ORM 仓库实现）。
type Audit struct {
	db   *sql.DB
	repo *orm.Repository[models.AuditLog]
	now  func() time.Time
}

// NewAudit 创建审计服务。
func NewAudit(db *sql.DB) *Audit {
	return &Audit{
		db:   db,
		repo: orm.NewRepository[models.AuditLog](orm.New(db)),
		now:  time.Now,
	}
}

// SetClock 替换时钟函数（测试用）；传入 nil 恢复系统时钟。
func (s *Audit) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	s.now = fn
}

// Record 写入一条审计日志。Action 必填，其余字段按长度截断。
func (s *Audit) Record(ctx context.Context, e AuditEntry) (*models.AuditLog, error) {
	e.Action = strings.TrimSpace(e.Action)
	if e.Action == "" {
		return nil, errors.New("audit: 动作不能为空")
	}
	rec := &models.AuditLog{
		UserID:      e.UserID,
		UserName:    truncateRunes(strings.TrimSpace(e.UserName), 80),
		Action:      truncateRunes(e.Action, 64),
		Description: truncateRunes(strings.TrimSpace(e.Description), 500),
		SubjectType: truncateRunes(strings.TrimSpace(e.SubjectType), 40),
		SubjectID:   e.SubjectID,
		IP:          truncateRunes(strings.TrimSpace(e.IP), 64),
		UserAgent:   truncateRunes(strings.TrimSpace(e.UserAgent), 255),
		CreatedAt:   s.now().Truncate(time.Second),
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// List 按条件分页查询审计日志（最新的在前）。
func (s *Audit) List(ctx context.Context, f AuditFilter) (*AuditList, error) {
	page := f.Page
	if page < 1 {
		page = 1
	}
	perPage := f.PerPage
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	q := s.repo.Query()
	if f.UserID > 0 {
		q = q.WhereEq("user_id", f.UserID)
	}
	if action := strings.TrimSpace(f.Action); action != "" {
		q = q.WhereEq("action", action)
	}
	if kw := strings.TrimSpace(f.Query); kw != "" {
		like := "%" + escapeLike(truncateRunes(kw, 100)) + "%"
		q = q.Where(`(user_name LIKE ? ESCAPE '\' OR action LIKE ? ESCAPE '\' OR description LIKE ? ESCAPE '\')`, like, like, like)
	}
	pg, err := q.OrderBy("id DESC").Paginate(ctx, page, perPage)
	if err != nil {
		return nil, err
	}
	return &AuditList{Items: pg.Items, Total: int(pg.Total), Page: pg.Page, PerPage: pg.PerPage}, nil
}

// Recent 返回最近的审计日志（后台仪表盘展示用）。
func (s *Audit) Recent(ctx context.Context, limit int) ([]models.AuditLog, error) {
	if limit < 1 {
		limit = 5
	}
	if limit > 50 {
		limit = 50
	}
	return s.repo.Query().OrderBy("id DESC").Limit(limit).Get(ctx)
}

// Count 返回审计日志总数。
func (s *Audit) Count(ctx context.Context) (int64, error) {
	return s.repo.Query().Count(ctx)
}

// PruneBefore 删除 createdAt 之前的审计日志，返回删除条数。
func (s *Audit) PruneBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.repo.Query().Where("created_at < ?", cutoff.Unix()).ForceDelete(ctx)
}
