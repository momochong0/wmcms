package services

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/momochong0/wmcms/cache"
)

const settingsCacheKey = "settings:all"

// DefaultSettings 是站点设置的默认值；数据库中没有记录时使用这些值。
var DefaultSettings = map[string]string{
	"site_title":       "wmcms",
	"site_tagline":     "用 Go 与 webmango 驱动的内容管理系统",
	"site_description": "基于 webmango 的轻量级内容管理系统，支持文章、分类、标签、页面、媒体库与定时发布。",
	"site_keywords":    "wmcms,webmango,Go,CMS",
	"footer_text":      "© 2026 wmcms。由 webmango 驱动。",
	"contact_email":    "",
	"icp_record":       "",
	"default_author":   "编辑部",
	"posts_per_page":   "6",
}

// SettingKeys 是允许通过后台维护的配置项（有序）。
var SettingKeys = []string{
	"site_title", "site_tagline", "site_description", "site_keywords",
	"footer_text", "contact_email", "icp_record", "default_author", "posts_per_page",
}

// Settings 提供站点设置的读取与保存；可接入缓存管理器减少每次请求的数据库查询。
type Settings struct {
	db    *sql.DB
	cache *cache.Manager
}

// NewSettings 创建设置服务。
func NewSettings(db *sql.DB) *Settings { return &Settings{db: db} }

// SetCache 为设置服务挂载缓存管理器（传入 nil 关闭缓存）。
func (s *Settings) SetCache(c *cache.Manager) { s.cache = c }

func isSettingKey(key string) bool {
	for _, k := range SettingKeys {
		if k == key {
			return true
		}
	}
	return false
}

// All 返回合并默认值后的全部设置（优先读取缓存）。
func (s *Settings) All(ctx context.Context) (map[string]string, error) {
	if s.cache != nil {
		var cached map[string]string
		if ok, err := s.cache.Get(ctx, settingsCacheKey, &cached); err == nil && ok && len(cached) > 0 {
			return cached, nil
		}
	}
	out := make(map[string]string, len(DefaultSettings))
	for k, v := range DefaultSettings {
		out[k] = v
	}
	rows, err := s.db.QueryContext(ctx, `SELECT "key", value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if isSettingKey(k) {
			out[k] = v
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.cache != nil {
		_ = s.cache.Set(ctx, settingsCacheKey, out)
	}
	return out, nil
}

// Get 读取单项设置，不存在时返回默认值。
func (s *Settings) Get(ctx context.Context, key string) (string, error) {
	if !isSettingKey(key) {
		return "", nil
	}
	if s.cache != nil {
		all, err := s.All(ctx)
		if err != nil {
			return "", err
		}
		return all[key], nil
	}
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE "key" = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSettings[key], nil
	}
	return v, err
}

// Int 读取整数型设置，解析失败时返回 def。
func (s *Settings) Int(ctx context.Context, key string, def int) int {
	v, err := s.Get(ctx, key)
	if err != nil {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

func validateSetting(key, value string) string {
	switch key {
	case "site_title":
		if strings.TrimSpace(value) == "" {
			return "站点标题不能为空"
		}
		if utf8.RuneCountInString(value) > 80 {
			return "站点标题不能超过 80 个字符"
		}
	case "site_tagline":
		if utf8.RuneCountInString(value) > 160 {
			return "站点副标题不能超过 160 个字符"
		}
	case "site_description":
		if utf8.RuneCountInString(value) > 300 {
			return "站点描述不能超过 300 个字符"
		}
	case "site_keywords":
		if utf8.RuneCountInString(value) > 200 {
			return "SEO 关键词不能超过 200 个字符"
		}
	case "footer_text":
		if utf8.RuneCountInString(value) > 300 {
			return "页脚文案不能超过 300 个字符"
		}
	case "contact_email":
		if value != "" && !validateEmail(value) {
			return "联系邮箱格式不正确"
		}
	case "icp_record":
		if utf8.RuneCountInString(value) > 100 {
			return "备案号不能超过 100 个字符"
		}
	case "default_author":
		if utf8.RuneCountInString(value) > 60 {
			return "默认作者名不能超过 60 个字符"
		}
	case "posts_per_page":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 50 {
			return "每页文章数必须是 1–50 之间的整数"
		}
	}
	return ""
}

// SetMany 校验并保存多项设置（仅允许 SettingKeys 中的键），保存后失效设置缓存。
func (s *Settings) SetMany(ctx context.Context, values map[string]string) error {
	errs := ValidationErrors{}
	keys := make([]string, 0, len(values))
	for k, v := range values {
		if !isSettingKey(k) {
			errs.Add(k, "未知的配置项")
			continue
		}
		values[k] = strings.TrimSpace(v)
		if msg := validateSetting(k, values[k]); msg != "" {
			errs.Add(k, msg)
		}
		keys = append(keys, k)
	}
	if errs.HasErrors() {
		return errs
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings("key", value, updated_at) VALUES(?,?,?)
			 ON CONFLICT("key") DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, values[k], now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.cache != nil {
		_, _ = s.cache.Forget(ctx, settingsCacheKey)
	}
	return nil
}
