// Package cache 提供可切换驱动的应用缓存：memory（单进程）、file（本地文件）与
// database（SQLite cache 表，多进程共享）。
//
// Manager 负责键前缀、默认 TTL 与 JSON 序列化，Store 只负责原始字节存取。
package cache

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound 表示键不存在或已过期（Store 通常以 bool 表示，不返回该错误）。
var ErrNotFound = errors.New("cache: 键不存在")

// Store 是缓存存储驱动接口。ttl <= 0 表示永不过期。
type Store interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) (bool, error)
	Flush(ctx context.Context) error
	Increment(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	Count(ctx context.Context) (int, error)
	Close() error
}

// Config 是缓存配置（对应 config/cache.yaml）。
type Config struct {
	Driver     string
	Prefix     string
	DefaultTTL time.Duration
	FileDir    string
	Table      string
}

// Manager 是带前缀与序列化的缓存管理器。
type Manager struct {
	store  Store
	prefix string
	ttl    time.Duration
	driver string
}

// NewManager 创建缓存管理器。
func NewManager(store Store, driver, prefix string, ttl time.Duration) *Manager {
	if store == nil {
		panic("cache: 存储驱动不能为空")
	}
	if ttl < 0 {
		ttl = 0
	}
	return &Manager{store: store, prefix: prefix, ttl: ttl, driver: driver}
}

// Driver 返回驱动名称。
func (m *Manager) Driver() string { return m.driver }

// DefaultTTL 返回默认过期时间。
func (m *Manager) DefaultTTL() time.Duration { return m.ttl }

// Prefix 返回键前缀。
func (m *Manager) Prefix() string { return m.prefix }

// Store 返回底层驱动。
func (m *Manager) Store() Store { return m.store }

func (m *Manager) fullKey(key string) string {
	return m.prefix + key
}

func effectiveTTL(ttl, def time.Duration) time.Duration {
	if ttl == 0 {
		return def
	}
	if ttl < 0 {
		return 0 // 负数表示永不过期
	}
	return ttl
}

// Has 判断键是否存在且未过期。
func (m *Manager) Has(ctx context.Context, key string) (bool, error) {
	_, ok, err := m.store.Get(ctx, m.fullKey(key))
	return ok, err
}

// Get 读取并反序列化到 dest；键不存在时返回 false, nil。dest 为 nil 时仅检查存在并丢弃值。
func (m *Manager) Get(ctx context.Context, key string, dest any) (bool, error) {
	raw, ok, err := m.store.Get(ctx, m.fullKey(key))
	if err != nil || !ok {
		return ok, err
	}
	if dest == nil {
		return true, nil
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return false, fmt.Errorf("cache: 反序列化键 %q 失败: %w", key, err)
	}
	return true, nil
}

// GetString 读取字符串值。
func (m *Manager) GetString(ctx context.Context, key string) (string, bool, error) {
	var s string
	ok, err := m.Get(ctx, key, &s)
	return s, ok, err
}

// Set 序列化并写入值；ttl == 0 使用默认 TTL，ttl < 0 永不过期。
func (m *Manager) Set(ctx context.Context, key string, value any, ttl ...time.Duration) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("cache: 序列化键 %q 失败: %w", key, err)
	}
	var t time.Duration
	if len(ttl) > 0 {
		t = ttl[0]
	}
	return m.store.Set(ctx, m.fullKey(key), raw, effectiveTTL(t, m.ttl))
}

// Forever 写入永不过期的值。
func (m *Manager) Forever(ctx context.Context, key string, value any) error {
	return m.Set(ctx, key, value, -1)
}

// Forget 删除键，返回是否确实存在。
func (m *Manager) Forget(ctx context.Context, key string) (bool, error) {
	return m.store.Delete(ctx, m.fullKey(key))
}

// Flush 清空当前驱动的全部缓存（注意：会清空同驱动中其它前缀的键）。
func (m *Manager) Flush(ctx context.Context) error {
	return m.store.Flush(ctx)
}

// Increment 原子递增一个整数键并返回新值；键不存在时从 0 开始。
// ttl 语义与 Set 相同。
func (m *Manager) Increment(ctx context.Context, key string, delta int64, ttl ...time.Duration) (int64, error) {
	var t time.Duration
	if len(ttl) > 0 {
		t = ttl[0]
	}
	return m.store.Increment(ctx, m.fullKey(key), delta, effectiveTTL(t, m.ttl))
}

// Count 返回当前存储中的缓存条目数（含其它前缀）。
func (m *Manager) Count(ctx context.Context) (int, error) {
	return m.store.Count(ctx)
}

// Close 关闭底层存储驱动。
func (m *Manager) Close() error { return m.store.Close() }

// Remember 是「读取缓存，缺失则计算并写入」的泛型助手。
// fn 返回错误时不会写入缓存，并把错误原样返回。
func Remember[T any](ctx context.Context, m *Manager, key string, ttl time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if m != nil {
		var cached T
		ok, err := m.Get(ctx, key, &cached)
		if err != nil {
			return zero, err
		}
		if ok {
			return cached, nil
		}
	}
	val, err := fn(ctx)
	if err != nil {
		return zero, err
	}
	if m != nil {
		if err := m.Set(ctx, key, val, ttl); err != nil {
			return val, err
		}
	}
	return val, nil
}

// ---------- 工厂 ----------

// Open 根据配置创建缓存管理器。
//   - memory: 进程内内存
//   - file: 本地文件（需要 FileDir）
//   - database: SQLite cache 表（需要 db 与 Table）
func Open(cfg Config, db *sql.DB) (*Manager, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = "memory"
	}
	prefix := cfg.Prefix
	ttl := cfg.DefaultTTL
	if ttl < 0 {
		ttl = 0
	}
	var (
		store Store
		err   error
	)
	switch driver {
	case "memory", "array":
		store = NewMemoryStore()
	case "file":
		store, err = NewFileStore(cfg.FileDir)
	case "database", "db", "sqlite":
		if db == nil {
			return nil, errors.New("cache: database 驱动需要数据库连接")
		}
		store, err = NewSQLiteStore(db, cfg.Table)
	default:
		return nil, fmt.Errorf("cache: 不支持的驱动 %q（可选 memory/file/database）", cfg.Driver)
	}
	if err != nil {
		return nil, err
	}
	return NewManager(store, driver, prefix, ttl), nil
}
