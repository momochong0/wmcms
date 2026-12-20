// Package services 是 wmcms 的业务层：封装数据访问、校验与领域逻辑，
// 供 HTTP 处理器、CLI 命令、队列任务与定时任务复用。
package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 常见业务错误。HTTP 层可通过 errors.Is 将其映射为合适的响应。
var (
	ErrNotFound           = errors.New("记录不存在")
	ErrInvalidCredentials = errors.New("邮箱或密码错误")
	ErrUserDisabled       = errors.New("账号已被停用")
	ErrRememberInvalid    = errors.New("记住我凭证无效或已过期")
	ErrSessionInvalid     = errors.New("会话已失效，请重新登录")
	ErrForbidden          = errors.New("没有权限执行该操作")
)

// ValidationErrors 保存字段级校验错误（字段名 -> 提示信息）。
type ValidationErrors map[string]string

// Add 添加字段错误（同一字段只保留第一条）。
func (v ValidationErrors) Add(field, msg string) {
	if _, ok := v[field]; !ok {
		v[field] = msg
	}
}

// HasErrors 判断是否存在校验错误。
func (v ValidationErrors) HasErrors() bool { return len(v) > 0 }

// Error 实现 error 接口，按字段名排序拼接错误信息。
func (v ValidationErrors) Error() string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+v[k])
	}
	return strings.Join(parts, "; ")
}

// dbtx 抽象 *sql.DB 与 *sql.Tx 的公共方法，便于在同一套函数里复用查询逻辑。
type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func toUnix(t time.Time) int64 { return t.Unix() }

func nullableUnix(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

func nullableID(id *int64) any {
	if id == nil {
		return nil
	}
	return *id
}

func timeFromUnix(sec int64) time.Time { return time.Unix(sec, 0).Local() }

func timePtrFromNull(n sql.NullInt64) *time.Time {
	if !n.Valid {
		return nil
	}
	t := time.Unix(n.Int64, 0).Local()
	return &t
}

func ptrInt64(v int64) *int64 { return &v }

// slugTables 是允许参与 slug 唯一性检查的表名白名单（防止 SQL 注入）。
var slugTables = map[string]bool{"articles": true, "pages": true, "categories": true, "tags": true}

// uniqueSlug 为 base 生成在同一张表中唯一的 slug：冲突时依次追加 -2、-3……
// excludeID 用于更新场景排除记录自身。
func uniqueSlug(ctx context.Context, q dbtx, table, base string, excludeID int64) (string, error) {
	if !slugTables[table] {
		return "", fmt.Errorf("services: 不允许的表 %s", table)
	}
	base = strings.Trim(base, "-")
	if base == "" {
		return "", errors.New("services: slug 不能为空")
	}
	if len(base) > 70 {
		base = strings.TrimRight(base[:70], "-")
	}
	for i := 1; i <= 500; i++ {
		candidate := base
		if i > 1 {
			candidate = fmt.Sprintf("%s-%d", base, i)
		}
		var exists int
		err := q.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT 1 FROM %s WHERE slug = ? AND id <> ? LIMIT 1`, table),
			candidate, excludeID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("services: 无法为 %q 生成唯一 slug", base)
}

// escapeLike 转义 LIKE 模式中的通配符，使用户输入按字面匹配。
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// truncateRunes 按字符（而非字节）截断字符串。
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
