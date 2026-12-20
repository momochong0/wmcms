// Package database 负责 SQLite 连接与迁移执行，是 wmcms 在 webmango 之上扩展的数据层。
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // 纯 Go SQLite 驱动，无需 CGO
)

// Migration 描述一次数据库结构变更。Up/Down 中的每条 SQL 会按顺序执行。
type Migration struct {
	Version string
	Name    string
	Up      []string
	Down    []string
}

// ResolvePath 把配置中的相对路径解析为相对于 basePath 的绝对路径。
func ResolvePath(basePath, p string) string {
	if p == "" {
		return basePath
	}
	if !filepath.IsAbs(p) && basePath != "" {
		p = filepath.Join(basePath, p)
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

// Open 打开 SQLite 数据库并启用 WAL、外键约束与忙等待。
// 为了让单进程内的并发读写简单可靠，连接池被限制为 1 条连接。
func Open(path string) (*sql.DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database: 数据库路径不能为空")
	}
	var dsn string
	if path == ":memory:" {
		dsn = "file::memory:"
	} else {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("database: 创建数据目录失败: %w", err)
		}
		dsn = "file:" + filepath.ToSlash(path)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	dsn += sep + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("database: 打开失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("database: 连接失败: %w", err)
	}
	return db, nil
}

const migrationsTableSQL = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	batch INTEGER NOT NULL,
	applied_at INTEGER NOT NULL
)`

// State 描述某个迁移当前的应用状态。
type State struct {
	Version   string
	Name      string
	Applied   bool
	Batch     int
	AppliedAt time.Time
}

func ensureMigrationsTable(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, migrationsTableSQL)
	if err != nil {
		return fmt.Errorf("database: 创建迁移记录表失败: %w", err)
	}
	return nil
}

// appliedVersions 返回已应用的 版本 -> 批次 映射。
func appliedVersions(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, `SELECT version, batch FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var v string
		var b int
		if err := rows.Scan(&v, &b); err != nil {
			return nil, err
		}
		out[v] = b
	}
	return out, rows.Err()
}

// Migrate 按顺序执行尚未应用的迁移（每个迁移独立事务），返回本次新应用的迁移列表。
func Migrate(ctx context.Context, db *sql.DB, all []Migration) ([]Migration, error) {
	if err := ensureMigrationsTable(ctx, db); err != nil {
		return nil, err
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("database: 读取迁移记录失败: %w", err)
	}
	nextBatch := 1
	for _, b := range applied {
		if b >= nextBatch {
			nextBatch = b + 1
		}
	}
	var done []Migration
	for _, m := range all {
		if _, ok := applied[m.Version]; ok {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return done, err
		}
		if err := execAll(ctx, tx, m.Up); err != nil {
			_ = tx.Rollback()
			return done, fmt.Errorf("迁移 %s (%s) 执行失败: %w", m.Version, m.Name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, name, batch, applied_at) VALUES(?,?,?,?)`,
			m.Version, m.Name, nextBatch, time.Now().Unix()); err != nil {
			_ = tx.Rollback()
			return done, fmt.Errorf("迁移 %s 记录失败: %w", m.Version, err)
		}
		if err := tx.Commit(); err != nil {
			return done, err
		}
		applied[m.Version] = nextBatch
		done = append(done, m)
	}
	return done, nil
}

// Rollback 回滚最近 steps 个批次的迁移，返回被回滚的迁移列表（按回滚顺序）。
func Rollback(ctx context.Context, db *sql.DB, all []Migration, steps int) ([]Migration, error) {
	if steps < 1 {
		steps = 1
	}
	if err := ensureMigrationsTable(ctx, db); err != nil {
		return nil, err
	}
	byVersion := make(map[string]Migration, len(all))
	for _, m := range all {
		byVersion[m.Version] = m
	}
	batchRows, err := db.QueryContext(ctx,
		`SELECT DISTINCT batch FROM schema_migrations ORDER BY batch DESC LIMIT ?`, steps)
	if err != nil {
		return nil, err
	}
	var batches []int
	for batchRows.Next() {
		var b int
		if err := batchRows.Scan(&b); err != nil {
			batchRows.Close()
			return nil, err
		}
		batches = append(batches, b)
	}
	if err := batchRows.Err(); err != nil {
		batchRows.Close()
		return nil, err
	}
	batchRows.Close()

	var rolled []Migration
	for _, batch := range batches {
		rows, err := db.QueryContext(ctx,
			`SELECT version FROM schema_migrations WHERE batch = ? ORDER BY version DESC`, batch)
		if err != nil {
			return rolled, err
		}
		var versions []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return rolled, err
			}
			versions = append(versions, v)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return rolled, err
		}
		rows.Close()

		for _, version := range versions {
			m, ok := byVersion[version]
			if !ok {
				return rolled, fmt.Errorf("回滚失败: 找不到迁移定义 %s", version)
			}
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return rolled, err
			}
			if err := execAll(ctx, tx, m.Down); err != nil {
				_ = tx.Rollback()
				return rolled, fmt.Errorf("回滚 %s (%s) 失败: %w", m.Version, m.Name, err)
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = ?`, m.Version); err != nil {
				_ = tx.Rollback()
				return rolled, err
			}
			if err := tx.Commit(); err != nil {
				return rolled, err
			}
			rolled = append(rolled, m)
		}
	}
	return rolled, nil
}

// Statuses 返回全部迁移（含尚未定义的已应用记录不会出现）的应用状态。
func Statuses(ctx context.Context, db *sql.DB, all []Migration) ([]State, error) {
	if err := ensureMigrationsTable(ctx, db); err != nil {
		return nil, err
	}
	type rec struct {
		batch int
		at    int64
	}
	rows, err := db.QueryContext(ctx, `SELECT version, batch, applied_at FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	recs := map[string]rec{}
	for rows.Next() {
		var v string
		var r rec
		if err := rows.Scan(&v, &r.batch, &r.at); err != nil {
			return nil, err
		}
		recs[v] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]State, 0, len(all))
	for _, m := range all {
		st := State{Version: m.Version, Name: m.Name}
		if r, ok := recs[m.Version]; ok {
			st.Applied = true
			st.Batch = r.batch
			st.AppliedAt = time.Unix(r.at, 0)
		}
		out = append(out, st)
	}
	return out, nil
}

// execAll 依次执行一组 SQL 语句。
func execAll(ctx context.Context, tx *sql.Tx, stmts []string) error {
	for _, stmt := range stmts {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
