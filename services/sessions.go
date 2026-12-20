package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/momochong0/wmcms/database/orm"
	"github.com/momochong0/wmcms/models"
)

// Sessions 管理后台登录会话的跟踪记录：设备列表、最后活动时间、强制下线与过期清理。
type Sessions struct {
	db   *sql.DB
	repo *orm.Repository[models.AdminSession]
	ttl  time.Duration
	now  func() time.Time
}

// NewSessions 创建会话跟踪服务。ttl 为会话的空闲有效期（最后一次活动后多久失效）。
func NewSessions(db *sql.DB, ttl time.Duration) *Sessions {
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	return &Sessions{
		db:   db,
		repo: orm.NewRepository[models.AdminSession](orm.New(db)),
		ttl:  ttl,
		now:  time.Now,
	}
}

// SetClock 替换时钟函数（测试用）；传入 nil 恢复系统时钟。
func (s *Sessions) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	s.now = fn
}

// TTL 返回空闲有效期。
func (s *Sessions) TTL() time.Duration { return s.ttl }

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Start 为用户创建一条新的登录会话跟踪记录。
// rememberSelector 非空时关联「记住我」令牌的 selector，撤销会话时可一并作废该令牌。
func (s *Sessions) Start(ctx context.Context, userID int64, ip, userAgent string, remember bool, rememberSelector string) (*models.AdminSession, error) {
	if userID <= 0 {
		return nil, errors.New("sessions: 用户 ID 不能为空")
	}
	id, err := randomToken(24)
	if err != nil {
		return nil, err
	}
	now := s.now().Truncate(time.Second)
	rec := &models.AdminSession{
		ID:               id,
		UserID:           userID,
		IP:               truncateRunes(ip, 64),
		UserAgent:        truncateRunes(userAgent, 255),
		Remember:         remember,
		RememberSelector: truncateRunes(rememberSelector, 64),
		LastActivityAt:   now,
		CreatedAt:        now,
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// Get 按 ID 查询会话记录（包含已撤销/过期记录）。
func (s *Sessions) Get(ctx context.Context, id string) (*models.AdminSession, error) {
	rec, err := s.repo.Find(ctx, id)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, ErrNotFound
	}
	return rec, err
}

// Touch 校验会话仍然有效并刷新最后活动时间；无效（不存在、已撤销、空闲超时）时返回 ErrNotFound。
func (s *Sessions) Touch(ctx context.Context, id string) (*models.AdminSession, error) {
	if id == "" {
		return nil, ErrNotFound
	}
	rec, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	now := s.now().Truncate(time.Second)
	if rec.RevokedAt != nil {
		return nil, ErrNotFound
	}
	if now.Sub(rec.LastActivityAt) > s.ttl {
		// 空闲超时：标记撤销，避免继续被当成活跃会话。
		rec.RevokedAt = &now
		if err := s.repo.Update(ctx, rec); err != nil {
			return nil, err
		}
		return nil, ErrNotFound
	}
	if _, err := s.repo.Query().WhereEq("id", id).Update(ctx, map[string]any{"last_activity_at": now}); err != nil {
		return nil, err
	}
	rec.LastActivityAt = now
	return rec, nil
}

// Revoke 强制下线指定会话；不存在返回 ErrNotFound，已撤销视为成功。
func (s *Sessions) Revoke(ctx context.Context, id string) error {
	rec, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if rec.RevokedAt != nil {
		return nil
	}
	now := s.now().Truncate(time.Second)
	rec.RevokedAt = &now
	if err := s.repo.Update(ctx, rec); err != nil {
		return err
	}
	// 同步作废关联的「记住我」令牌，避免被强制下线的设备凭持久 Cookie 自动登录。
	if rec.RememberSelector != "" {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM remember_tokens WHERE selector = ?`, rec.RememberSelector)
	}
	return nil
}

// RevokeIfActive 尽力撤销会话（不存在或已撤销不视为错误），用于退出登录清理。
func (s *Sessions) RevokeIfActive(ctx context.Context, id string) {
	if id == "" {
		return
	}
	_ = s.Revoke(ctx, id)
}

// RevokeByUser 撤销某用户的全部活跃会话（exceptID 非空时保留该会话），返回受影响行数。
func (s *Sessions) RevokeByUser(ctx context.Context, userID int64, exceptID string) (int64, error) {
	if userID <= 0 {
		return 0, errors.New("sessions: 用户 ID 不能为空")
	}
	now := s.now().Truncate(time.Second)
	q := s.repo.Query().WhereEq("user_id", userID).Where("revoked_at IS NULL")
	if exceptID != "" {
		q = q.Where("id <> ?", exceptID)
	}
	return q.Update(ctx, map[string]any{"revoked_at": now})
}

// ListActive 返回某用户当前活跃（未撤销且未空闲超时）的会话，按最近活动倒序。
func (s *Sessions) ListActive(ctx context.Context, userID int64) ([]models.AdminSession, error) {
	now := s.now().Truncate(time.Second)
	cutoff := now.Add(-s.ttl)
	items, err := s.repo.Query().
		WhereEq("user_id", userID).
		Where("revoked_at IS NULL").
		Where("last_activity_at >= ?", cutoff.Unix()).
		OrderBy("last_activity_at DESC, created_at DESC").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	return items, nil
}

// List 返回全部会话记录（可按用户过滤，limit <= 0 默认 50），用于 CLI 查看。
func (s *Sessions) List(ctx context.Context, userID int64, includeRevoked bool, limit int) ([]models.AdminSession, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	q := s.repo.Query()
	if userID > 0 {
		q = q.WhereEq("user_id", userID)
	}
	if !includeRevoked {
		q = q.Where("revoked_at IS NULL")
	}
	return q.OrderBy("last_activity_at DESC, id ASC").Limit(limit).Get(ctx)
}

// CountActive 统计当前活跃会话总数。
func (s *Sessions) CountActive(ctx context.Context) (int64, error) {
	cutoff := s.now().Truncate(time.Second).Add(-s.ttl)
	return s.repo.Query().Where("revoked_at IS NULL").Where("last_activity_at >= ?", cutoff.Unix()).Count(ctx)
}

// Prune 删除空闲时间早于 TTL 的会话记录，返回删除条数。
func (s *Sessions) Prune(ctx context.Context) (int64, error) {
	return s.PruneBefore(ctx, s.now().Add(-s.ttl))
}

// PruneBefore 删除最后活动时间早于 cutoff 的会话记录（包括已撤销与过期），返回删除条数。
func (s *Sessions) PruneBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.repo.Query().Where("last_activity_at < ?", cutoff.Unix()).ForceDelete(ctx)
}

// SessionRow 是带用户信息与会话状态的活跃会话视图（管理员查看全部设备用）。
type SessionRow struct {
	Session   models.AdminSession
	UserName  string
	UserEmail string
	Current   bool
}

// ListActiveAll 返回全部尚未撤销且未空闲超时的活跃会话（含用户信息），按最近活动倒序。
func (s *Sessions) ListActiveAll(ctx context.Context, limit int) ([]SessionRow, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	cutoff := s.now().Truncate(time.Second).Add(-s.ttl).Unix()
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.user_id, s.ip, s.user_agent, s.remember, s.remember_selector,
		s.last_activity_at, s.created_at, s.revoked_at, COALESCE(u.name, ''), COALESCE(u.email, '')
		FROM admin_sessions s LEFT JOIN users u ON u.id = s.user_id
		WHERE s.revoked_at IS NULL AND s.last_activity_at >= ?
		ORDER BY s.last_activity_at DESC, s.id ASC LIMIT ?`, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SessionRow, 0)
	for rows.Next() {
		var r SessionRow
		var remember int
		var last, created int64
		var revoked sql.NullInt64
		if err := rows.Scan(&r.Session.ID, &r.Session.UserID, &r.Session.IP, &r.Session.UserAgent, &remember, &r.Session.RememberSelector,
			&last, &created, &revoked, &r.UserName, &r.UserEmail); err != nil {
			return nil, err
		}
		r.Session.Remember = remember == 1
		r.Session.LastActivityAt = timeFromUnix(last)
		r.Session.CreatedAt = timeFromUnix(created)
		if revoked.Valid {
			t := timeFromUnix(revoked.Int64)
			r.Session.RevokedAt = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
