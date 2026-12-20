package services

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/momochong0/wmcms/database/orm"
	"github.com/momochong0/wmcms/models"
)

// Remember 实现「记住我」持久令牌：Cookie 值为 selector:validator，
// 服务端只保存 validator 的 SHA-256 哈希；每次自动登录后轮换为新令牌（一次性使用）。
type Remember struct {
	db  *sql.DB
	orm *orm.DB
	ttl time.Duration
	now func() time.Time

	cookieName     string
	cookiePath     string
	cookieSecure   bool
	cookieSameSite http.SameSite
}

// CookieConfig 是「记住我」Cookie 的名称与属性配置。
type CookieConfig struct {
	Name     string
	Path     string
	Secure   bool
	SameSite http.SameSite
}

// SetCookieConfig 设置「记住我」Cookie 属性（由 bootstrap 从 session.yaml 读取）。
func (r *Remember) SetCookieConfig(c CookieConfig) {
	if c.Name != "" {
		r.cookieName = c.Name
	}
	if c.Path != "" {
		r.cookiePath = c.Path
	}
	r.cookieSecure = c.Secure
	r.cookieSameSite = c.SameSite
}

// CookieConfig 返回当前 Cookie 配置（未设置时返回默认值）。
func (r *Remember) CookieConfig() CookieConfig {
	c := CookieConfig{Name: r.cookieName, Path: r.cookiePath, Secure: r.cookieSecure, SameSite: r.cookieSameSite}
	if c.Name == "" {
		c.Name = "wmcms_remember"
	}
	if c.Path == "" {
		c.Path = "/"
	}
	if c.SameSite == 0 {
		c.SameSite = http.SameSiteLaxMode
	}
	return c
}

// NewRemember 创建记住我令牌服务。ttl 为令牌有效期（默认 30 天）。
func NewRemember(db *sql.DB, ttl time.Duration) *Remember {
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	return &Remember{db: db, orm: orm.New(db), ttl: ttl, now: time.Now,
		cookieName: "wmcms_remember", cookiePath: "/", cookieSameSite: http.SameSiteLaxMode}
}

// SetClock 替换时钟函数（测试用）；传入 nil 恢复系统时钟。
func (r *Remember) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	r.now = fn
}

// TTL 返回令牌有效期。
func (r *Remember) TTL() time.Duration { return r.ttl }

func hashRemember(selector, validator string) string {
	sum := sha256.Sum256([]byte(selector + ":" + validator))
	return hex.EncodeToString(sum[:])
}

// ParseRememberCookie 把 Cookie 值拆分为 selector 与 validator。
func ParseRememberCookie(raw string) (selector, validator string, ok bool) {
	raw = strings.TrimSpace(raw)
	selector, validator, ok = strings.Cut(raw, ":")
	if !ok || selector == "" || validator == "" || len(selector) > 64 || len(validator) > 128 {
		return "", "", false
	}
	for _, r := range selector {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", "", false
		}
	}
	return selector, validator, true
}

func (r *Remember) issueTx(ctx context.Context, db *orm.DB, userID int64, ip, ua string) (string, error) {
	selector, err := randomToken(12)
	if err != nil {
		return "", err
	}
	validator, err := randomToken(32)
	if err != nil {
		return "", err
	}
	now := r.now().Truncate(time.Second)
	rec := &models.RememberToken{
		UserID:    userID,
		Selector:  selector,
		TokenHash: hashRemember(selector, validator),
		IP:        truncateRunes(ip, 64),
		UserAgent: truncateRunes(ua, 255),
		ExpiresAt: now.Add(r.ttl),
		CreatedAt: now,
	}
	if err := orm.NewRepository[models.RememberToken](db).Create(ctx, rec); err != nil {
		return "", err
	}
	return selector + ":" + validator, nil
}

// Issue 为用户签发一个新的记住我令牌，返回写入 Cookie 的原始值。
func (r *Remember) Issue(ctx context.Context, userID int64, ip, ua string) (string, error) {
	if userID <= 0 {
		return "", errors.New("remember: 用户 ID 不能为空")
	}
	return r.issueTx(ctx, r.orm, userID, ip, ua)
}

// Consume 校验并轮换记住我令牌：成功时返回用户 ID 与新 Cookie 值，旧令牌立即失效。
// 失败返回 ErrRememberInvalid；数据库错误原样包装返回。
func (r *Remember) Consume(ctx context.Context, raw string) (int64, string, error) {
	selector, validator, ok := ParseRememberCookie(raw)
	if !ok {
		return 0, "", ErrRememberInvalid
	}
	var userID int64
	var newCookie string
	err := r.orm.Transaction(ctx, func(ctx context.Context, tx *orm.DB) error {
		repo := orm.NewRepository[models.RememberToken](tx)
		rec, err := repo.Query().WhereEq("selector", selector).First(ctx)
		if errors.Is(err, orm.ErrNotFound) {
			return ErrRememberInvalid
		}
		if err != nil {
			return err
		}
		now := r.now().Truncate(time.Second)
		if !rec.ExpiresAt.After(now) {
			_ = repo.Delete(ctx, rec)
			return ErrRememberInvalid
		}
		want := hashRemember(selector, validator)
		if subtle.ConstantTimeCompare([]byte(want), []byte(rec.TokenHash)) != 1 {
			return ErrRememberInvalid
		}
		userID = rec.UserID
		// 一次性令牌：删除旧记录并签发新令牌。
		if err := repo.Delete(ctx, rec); err != nil {
			return err
		}
		newCookie, err = r.issueTx(ctx, tx, rec.UserID, rec.IP, rec.UserAgent)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrRememberInvalid) {
			return 0, "", ErrRememberInvalid
		}
		return 0, "", err
	}
	return userID, newCookie, nil
}

// Revoke 删除 Cookie 对应的令牌（退出登录时调用）；令牌不存在不视为错误。
func (r *Remember) Revoke(ctx context.Context, raw string) error {
	selector, _, ok := ParseRememberCookie(raw)
	if !ok {
		return nil
	}
	_, err := orm.NewRepository[models.RememberToken](r.orm).Query().WhereEq("selector", selector).ForceDelete(ctx)
	return err
}

// RevokeByUser 撤销某用户的全部记住我令牌，返回删除条数。
func (r *Remember) RevokeByUser(ctx context.Context, userID int64) (int64, error) {
	if userID <= 0 {
		return 0, errors.New("remember: 用户 ID 不能为空")
	}
	return orm.NewRepository[models.RememberToken](r.orm).Query().WhereEq("user_id", userID).ForceDelete(ctx)
}

// Prune 清理已过期的记住我令牌，返回删除条数。
func (r *Remember) Prune(ctx context.Context) (int64, error) {
	return orm.NewRepository[models.RememberToken](r.orm).Query().
		Where("expires_at <= ?", r.now().Unix()).ForceDelete(ctx)
}
