package cache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var cacheTablePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SQLiteStore 使用 SQLite 的 cache 表存储缓存，多进程（HTTP worker、queue、schedule）共享。
type SQLiteStore struct {
	db    *sql.DB
	table string
	now   func() time.Time
}

// NewSQLiteStore 创建数据库缓存驱动；表不存在时自动创建。
func NewSQLiteStore(db *sql.DB, table string) (*SQLiteStore, error) {
	if db == nil {
		return nil, errors.New("cache: 数据库连接不能为空")
	}
	table = tableName(table)
	if !cacheTablePattern.MatchString(table) {
		return nil, fmt.Errorf("cache: 非法表名 %q", table)
	}
	s := &SQLiteStore{db: db, table: table, now: time.Now}
	if err := s.ensure(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}

func tableName(table string) string {
	if table == "" {
		return "cache"
	}
	return table
}

// Table 返回缓存表名。
func (s *SQLiteStore) Table() string { return s.table }

func (s *SQLiteStore) clock() time.Time {
	if s.now == nil {
		return time.Now()
	}
	return s.now()
}

func (s *SQLiteStore) ensure(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS "` + s.table + `" (
			"key" TEXT PRIMARY KEY,
			"value" BLOB NOT NULL,
			"expires_at" INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS "idx_` + s.table + `_expires_at" ON "` + s.table + `" ("expires_at")`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("cache: 初始化表 %s 失败: %w", s.table, err)
		}
	}
	return nil
}

func (s *SQLiteStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	var value []byte
	var expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT "value", "expires_at" FROM "`+s.table+`" WHERE "key" = ?`, key).Scan(&value, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("cache: 读取键 %q 失败: %w", key, err)
	}
	if expires > 0 && s.clock().UnixNano() >= expires {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM "`+s.table+`" WHERE "key" = ?`, key)
		return nil, false, nil
	}
	return append([]byte(nil), value...), true, nil
}

func (s *SQLiteStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	var expires int64
	if ttl > 0 {
		expires = s.clock().Add(ttl).UnixNano()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO "`+s.table+`" ("key", "value", "expires_at") VALUES(?,?,?)
		 ON CONFLICT("key") DO UPDATE SET "value" = excluded."value", "expires_at" = excluded."expires_at"`,
		key, value, expires)
	if err != nil {
		return fmt.Errorf("cache: 写入键 %q 失败: %w", key, err)
	}
	return nil
}

func (s *SQLiteStore) Delete(ctx context.Context, key string) (bool, error) {
	var expires int64
	err := s.db.QueryRowContext(ctx, `SELECT "expires_at" FROM "`+s.table+`" WHERE "key" = ?`, key).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM "`+s.table+`" WHERE "key" = ?`, key); err != nil {
		return false, err
	}
	if expires > 0 && s.clock().UnixNano() >= expires {
		return false, nil
	}
	return true, nil
}

func (s *SQLiteStore) Flush(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM "`+s.table+`"`)
	if err != nil {
		return fmt.Errorf("cache: 清空表 %s 失败: %w", s.table, err)
	}
	return nil
}

func (s *SQLiteStore) Increment(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var raw []byte
	var expires int64
	err = tx.QueryRowContext(ctx,
		`SELECT "value", "expires_at" FROM "`+s.table+`" WHERE "key" = ?`, key).Scan(&raw, &expires)
	var cur int64
	now := s.clock().UnixNano()
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, err
	case expires > 0 && now >= expires:
	default:
		if n, perr := strconv.ParseInt(string(raw), 10, 64); perr == nil {
			cur = n
		}
	}
	next := cur + delta
	var newExpires int64
	if ttl > 0 {
		newExpires = now + int64(ttl)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO "`+s.table+`" ("key", "value", "expires_at") VALUES(?,?,?)
		 ON CONFLICT("key") DO UPDATE SET "value" = excluded."value", "expires_at" = excluded."expires_at"`,
		key, []byte(strconv.FormatInt(next, 10)), newExpires); err != nil {
		return 0, fmt.Errorf("cache: 递增键 %q 失败: %w", key, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return next, nil
}

func (s *SQLiteStore) Count(ctx context.Context) (int, error) {
	s.PurgeExpired(ctx)
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "`+s.table+`"`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// PurgeExpired 清理已过期条目，返回删除行数。
func (s *SQLiteStore) PurgeExpired(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM "`+s.table+`" WHERE "expires_at" > 0 AND "expires_at" <= ?`, s.clock().UnixNano())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *SQLiteStore) Close() error { return nil }
