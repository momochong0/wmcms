package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/event"

	"github.com/momochong0/wmcms/database/orm"
	"github.com/momochong0/wmcms/events"
	"github.com/momochong0/wmcms/models"
)

// NotificationPage 是分页后的站内通知列表。
type NotificationPage struct {
	Items   []models.Notification
	Total   int
	Page    int
	PerPage int
}

// Notifications 提供站内通知的发送、未读统计、已读标记与清理（基于 ORM 仓库实现）。
// 新通知创建后会通过 webmango 事件分发器发出 notification.created 事件，供实时通道推送。
type Notifications struct {
	db     *sql.DB
	repo   *orm.Repository[models.Notification]
	events *event.Dispatcher
	now    func() time.Time
}

// NewNotifications 创建通知服务。
func NewNotifications(db *sql.DB, d *event.Dispatcher) *Notifications {
	return &Notifications{
		db:     db,
		repo:   orm.NewRepository[models.Notification](orm.New(db)),
		events: d,
		now:    time.Now,
	}
}

// SetClock 替换时钟函数（测试用）；传入 nil 恢复系统时钟。
func (s *Notifications) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	s.now = fn
}

func normalizeNotificationType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "success", "warning", "error", "info":
		return strings.ToLower(strings.TrimSpace(t))
	default:
		return "info"
	}
}

func (s *Notifications) emit(n *models.Notification) {
	if s.events == nil || n == nil {
		return
	}
	s.events.Emit(events.NotificationCreated, events.NotificationEvent{Notification: n, At: time.Now()})
}

// Notify 给指定用户发送一条站内通知。
func (s *Notifications) Notify(ctx context.Context, userID int64, typ, title, body, url string) (*models.Notification, error) {
	errs := ValidationErrors{}
	if userID <= 0 {
		errs.Add("user_id", "接收用户不能为空")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		errs.Add("title", "通知标题不能为空")
	} else if len([]rune(title)) > 120 {
		title = truncateRunes(title, 120)
	}
	url = strings.TrimSpace(url)
	if url != "" && !strings.HasPrefix(url, "/") {
		url = ""
	}
	if errs.HasErrors() {
		return nil, errs
	}
	rec := &models.Notification{
		UserID:    userID,
		Type:      normalizeNotificationType(typ),
		Title:     title,
		Body:      truncateRunes(strings.TrimSpace(body), 500),
		URL:       truncateRunes(url, 300),
		CreatedAt: s.now().Truncate(time.Second),
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return nil, err
	}
	s.emit(rec)
	return rec, nil
}

// NotifyAdmins 给所有启用状态的管理员发送站内通知，返回成功发送数量。
func (s *Notifications) NotifyAdmins(ctx context.Context, typ, title, body, url string) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM users WHERE role = ? AND active = 1 ORDER BY id ASC`, models.RoleAdmin)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	sent := 0
	for _, id := range ids {
		if _, err := s.Notify(ctx, id, typ, title, body, url); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// ListForUser 返回用户的通知列表（最新的在前）；unreadOnly 为 true 时仅返回未读。
func (s *Notifications) ListForUser(ctx context.Context, userID int64, unreadOnly bool, limit int) ([]models.Notification, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	q := s.repo.Query().WhereEq("user_id", userID)
	if unreadOnly {
		q = q.WhereNull("read_at")
	}
	return q.OrderBy("id DESC").Limit(limit).Get(ctx)
}

// Paginate 分页查询用户通知。
func (s *Notifications) Paginate(ctx context.Context, userID int64, unreadOnly bool, page, perPage int) (*NotificationPage, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 15
	}
	if perPage > 100 {
		perPage = 100
	}
	q := s.repo.Query().WhereEq("user_id", userID)
	if unreadOnly {
		q = q.WhereNull("read_at")
	}
	pg, err := q.OrderBy("id DESC").Paginate(ctx, page, perPage)
	if err != nil {
		return nil, err
	}
	return &NotificationPage{Items: pg.Items, Total: int(pg.Total), Page: pg.Page, PerPage: pg.PerPage}, nil
}

// UnreadCount 返回用户未读通知数量。
func (s *Notifications) UnreadCount(ctx context.Context, userID int64) (int64, error) {
	return s.repo.Query().WhereEq("user_id", userID).WhereNull("read_at").Count(ctx)
}

// MarkRead 标记指定通知为已读（仅限本人通知）；不存在或不属于该用户返回 ErrNotFound。
func (s *Notifications) MarkRead(ctx context.Context, userID, id int64) error {
	rec, err := s.repo.Find(ctx, id)
	if errors.Is(err, orm.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if rec.UserID != userID {
		return ErrNotFound
	}
	if rec.ReadAt != nil {
		return nil
	}
	now := s.now().Truncate(time.Second)
	rec.ReadAt = &now
	return s.repo.Update(ctx, rec)
}

// MarkAllRead 把用户全部未读通知标记为已读，返回更新条数。
func (s *Notifications) MarkAllRead(ctx context.Context, userID int64) (int64, error) {
	now := s.now().Truncate(time.Second)
	return s.repo.Query().WhereEq("user_id", userID).WhereNull("read_at").Update(ctx, map[string]any{"read_at": now})
}

// Delete 删除用户的一条通知；不存在或不属于该用户返回 ErrNotFound。
func (s *Notifications) Delete(ctx context.Context, userID, id int64) error {
	rec, err := s.repo.Find(ctx, id)
	if errors.Is(err, orm.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if rec.UserID != userID {
		return ErrNotFound
	}
	return s.repo.Delete(ctx, rec)
}

// PruneBefore 删除 createdAt 之前的通知，返回删除条数。
func (s *Notifications) PruneBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.repo.Query().Where("created_at < ?", cutoff.Unix()).ForceDelete(ctx)
}
