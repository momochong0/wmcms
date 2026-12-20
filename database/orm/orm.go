// Package orm 在 database/sql 之上提供轻量级 ActiveRecord 风格的数据访问层：
// 结构体映射、链式查询、CRUD 仓库、软删除、时间戳与分页。
//
// 设计目标：
//   - 零外部依赖，继续使用纯 Go 的 modernc.org/sqlite；
//   - 与现有 SQL 迁移兼容：time.Time 默认按 Unix 秒存取，bool 按 0/1 存取；
//   - 只做「够用」的抽象，复杂查询仍可直接使用 database/sql。
package orm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNotFound 表示按条件未查询到记录。
var ErrNotFound = errors.New("orm: 记录不存在")

// Executor 抽象 *sql.DB 与 *sql.Tx 的公共方法，便于仓库在事务内复用。
type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB 是 ORM 的入口，可包装连接池或事务。
type DB struct {
	exec  Executor
	sqlDB *sql.DB
}

// New 用连接池创建 ORM 入口。
func New(db *sql.DB) *DB {
	if db == nil {
		panic("orm: 数据库连接不能为空")
	}
	return &DB{exec: db, sqlDB: db}
}

// WithTx 返回绑定到事务的 ORM 入口；事务提交/回滚后不应继续使用。
func (db *DB) WithTx(tx *sql.Tx) *DB {
	if tx == nil {
		panic("orm: 事务不能为空")
	}
	return &DB{exec: tx}
}

// SQL 返回底层连接池；通过事务创建时返回 nil。
func (db *DB) SQL() *sql.DB { return db.sqlDB }

// Executor 返回底层执行器。
func (db *DB) Executor() Executor { return db.exec }

// Transaction 在事务中执行 fn；fn 返回错误时自动回滚。
func (db *DB) Transaction(ctx context.Context, fn func(ctx context.Context, tx *DB) error) error {
	if db.sqlDB == nil {
		return errors.New("orm: 事务只能从连接池开始")
	}
	tx, err := db.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(ctx, db.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// NewQuery 创建泛型查询。
func NewQuery[T any](db *DB) *Query[T] { return newQuery[T](db) }

// NewRepository 创建泛型仓库。
func NewRepository[T any](db *DB) *Repository[T] { return newRepository[T](db) }

// Exec 执行一条 SQL 并返回结果。
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.exec.ExecContext(ctx, query, args...)
}

// QueryRow 执行单行查询。
func (db *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return db.exec.QueryRowContext(ctx, query, args...)
}

// Query 执行多行查询。
func (db *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.exec.QueryContext(ctx, query, args...)
}

// Ping 检查数据库连通性。
func (db *DB) Ping(ctx context.Context) error {
	if db.sqlDB == nil {
		return nil
	}
	return db.sqlDB.PingContext(ctx)
}

// MustDB 在错误不可恢复的装配阶段使用：连接为空时 panic。
func MustDB(db *DB) *DB {
	if db == nil {
		panic("orm: 数据库入口不能为空")
	}
	return db
}

func wrapError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return err
	}
	return fmt.Errorf("orm: %s 失败: %w", op, err)
}
