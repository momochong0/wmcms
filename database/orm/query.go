package orm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

type whereClause struct {
	expr string
	args []any
	or   bool
}

// Query 是泛型链式查询。方法返回自身以便链式调用；错误会在执行时返回。
type Query[T any] struct {
	db          *DB
	m           *meta
	where       []whereClause
	order       []string
	limit       int
	offset      int
	columns     []string
	withDeleted bool
	onlyDeleted bool
	err         error
}

func newQuery[T any](db *DB) *Query[T] {
	return &Query[T]{db: db, m: modelMeta[T]()}
}

func (q *Query[T]) clone() *Query[T] {
	cp := *q
	cp.where = append([]whereClause(nil), q.where...)
	cp.order = append([]string(nil), q.order...)
	cp.columns = append([]string(nil), q.columns...)
	return &cp
}

// Where 追加一个 AND 条件（使用 ? 占位符）。
func (q *Query[T]) Where(expr string, args ...any) *Query[T] {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		q.err = errors.New("orm: Where 条件不能为空")
		return q
	}
	q.where = append(q.where, whereClause{expr: expr, args: args})
	return q
}

// OrWhere 追加一个 OR 条件；与其它条件组合时按 SQL 优先级执行。
func (q *Query[T]) OrWhere(expr string, args ...any) *Query[T] {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		q.err = errors.New("orm: OrWhere 条件不能为空")
		return q
	}
	q.where = append(q.where, whereClause{expr: expr, args: args, or: true})
	return q
}

// WhereEq 追加 column = value 条件。
func (q *Query[T]) WhereEq(column string, value any) *Query[T] {
	col, err := q.resolveColumn(column)
	if err != nil {
		q.err = err
		return q
	}
	return q.Where(quoteIdent(col)+" = ?", normalizeValue(value))
}

// WhereIn 追加 column IN (...) 条件；空列表会生成恒假条件。
func (q *Query[T]) WhereIn(column string, values []any) *Query[T] {
	col, err := q.resolveColumn(column)
	if err != nil {
		q.err = err
		return q
	}
	if len(values) == 0 {
		return q.Where("1 = 0")
	}
	marks := make([]string, len(values))
	args := make([]any, len(values))
	for i, v := range values {
		marks[i] = "?"
		args[i] = normalizeValue(v)
	}
	return q.Where(quoteIdent(col)+" IN ("+strings.Join(marks, ", ")+")", args...)
}

// WhereNull 追加 column IS NULL 条件。
func (q *Query[T]) WhereNull(column string) *Query[T] {
	col, err := q.resolveColumn(column)
	if err != nil {
		q.err = err
		return q
	}
	return q.Where(quoteIdent(col) + " IS NULL")
}

// WhereNotNull 追加 column IS NOT NULL 条件。
func (q *Query[T]) WhereNotNull(column string) *Query[T] {
	col, err := q.resolveColumn(column)
	if err != nil {
		q.err = err
		return q
	}
	return q.Where(quoteIdent(col) + " IS NOT NULL")
}

// OrderBy 追加排序表达式，例如 "created_at DESC"。
func (q *Query[T]) OrderBy(expr string) *Query[T] {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		q.err = errors.New("orm: OrderBy 不能为空")
		return q
	}
	q.order = append(q.order, expr)
	return q
}

// Limit 设置最大返回行数。
func (q *Query[T]) Limit(n int) *Query[T] {
	if n < 0 {
		n = 0
	}
	q.limit = n
	return q
}

// Offset 设置跳过行数。
func (q *Query[T]) Offset(n int) *Query[T] {
	if n < 0 {
		n = 0
	}
	q.offset = n
	return q
}

// Select 指定返回列（列名或字段名）。
func (q *Query[T]) Select(columns ...string) *Query[T] {
	out := make([]string, 0, len(columns))
	for _, c := range columns {
		col, err := q.resolveColumn(c)
		if err != nil {
			q.err = err
			return q
		}
		out = append(out, col)
	}
	q.columns = out
	return q
}

// WithDeleted 让查询包含软删除记录。
func (q *Query[T]) WithDeleted() *Query[T] {
	q.withDeleted = true
	q.onlyDeleted = false
	return q
}

// OnlyDeleted 只查询软删除记录。
func (q *Query[T]) OnlyDeleted() *Query[T] {
	q.onlyDeleted = true
	q.withDeleted = true
	return q
}

func (q *Query[T]) resolveColumn(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("orm: 列名不能为空")
	}
	if _, ok := q.m.byColumn[name]; ok {
		return name, nil
	}
	for _, f := range q.m.fields {
		if f.name == name {
			return f.column, nil
		}
	}
	return "", fmt.Errorf("orm: 未知列 %q（表 %s）", name, q.m.table)
}

// whereSQL 返回 WHERE 子句（不含 WHERE 关键字）及参数。
func (q *Query[T]) whereSQL() (string, []any) {
	parts := make([]string, 0, len(q.where)+2)
	args := make([]any, 0, len(q.where))
	if q.m.deleted != nil {
		switch {
		case q.onlyDeleted:
			parts = append(parts, quoteIdent(q.m.deleted.column)+" IS NOT NULL")
		case !q.withDeleted:
			parts = append(parts, quoteIdent(q.m.deleted.column)+" IS NULL")
		}
	}
	if len(q.where) > 0 {
		var b strings.Builder
		for i, c := range q.where {
			if i == 0 {
				b.WriteString("(")
				b.WriteString(c.expr)
			} else if c.or {
				b.WriteString(" OR ")
				b.WriteString(c.expr)
			} else {
				b.WriteString(" AND ")
				b.WriteString(c.expr)
			}
			args = append(args, c.args...)
		}
		b.WriteString(")")
		parts = append(parts, b.String())
	}
	return strings.Join(parts, " AND "), args
}

func (q *Query[T]) selectSQL(withOrder bool) (string, []any) {
	columns := q.columns
	if len(columns) == 0 {
		columns = q.m.columnNames()
	}
	quoted := make([]string, len(columns))
	for i, c := range columns {
		quoted[i] = quoteIdent(c)
	}
	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(strings.Join(quoted, ", "))
	b.WriteString(" FROM ")
	b.WriteString(quoteIdent(q.m.table))
	where, args := q.whereSQL()
	if where != "" {
		b.WriteString(" WHERE ")
		b.WriteString(where)
	}
	if withOrder && len(q.order) > 0 {
		b.WriteString(" ORDER BY ")
		b.WriteString(strings.Join(q.order, ", "))
	}
	if q.limit > 0 {
		b.WriteString(" LIMIT ?")
		args = append(args, q.limit)
	} else if q.offset > 0 {
		b.WriteString(" LIMIT -1")
	}
	if q.offset > 0 {
		b.WriteString(" OFFSET ?")
		args = append(args, q.offset)
	}
	return b.String(), args
}

// Get 执行查询并返回记录列表。
func (q *Query[T]) Get(ctx context.Context) ([]T, error) {
	if q.err != nil {
		return nil, q.err
	}
	columns := q.columns
	if len(columns) == 0 {
		columns = q.m.columnNames()
	}
	plan, err := buildScanPlan(q.m, columns)
	if err != nil {
		return nil, err
	}
	sqlText, args := q.selectSQL(true)
	rows, err := q.db.exec.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, wrapError("查询 "+q.m.table, err)
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		var item T
		v := reflect.ValueOf(&item).Elem()
		if err := rows.Scan(plan.dests...); err != nil {
			return nil, wrapError("扫描 "+q.m.table, err)
		}
		for _, setter := range plan.setters {
			setter(v)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapError("遍历 "+q.m.table, err)
	}
	return out, nil
}

// First 返回第一条记录；没有记录时返回 ErrNotFound。
func (q *Query[T]) First(ctx context.Context) (*T, error) {
	one := q.clone().Limit(1)
	items, err := one.Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return &items[0], nil
}

// Count 返回满足条件的记录数。
func (q *Query[T]) Count(ctx context.Context) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	where, args := q.whereSQL()
	sqlText := "SELECT COUNT(*) FROM " + quoteIdent(q.m.table)
	if where != "" {
		sqlText += " WHERE " + where
	}
	var n int64
	if err := q.db.exec.QueryRowContext(ctx, sqlText, args...).Scan(&n); err != nil {
		return 0, wrapError("统计 "+q.m.table, err)
	}
	return n, nil
}

// Exists 判断是否存在满足条件的记录。
func (q *Query[T]) Exists(ctx context.Context) (bool, error) {
	n, err := q.clone().Limit(1).Count(ctx)
	return n > 0, err
}

// Pluck 返回单列值列表。
func (q *Query[T]) Pluck(ctx context.Context, column string) ([]any, error) {
	one := q.clone().Select(column)
	if one.err != nil {
		return nil, one.err
	}
	sqlText, args := one.selectSQL(true)
	rows, err := one.db.exec.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, wrapError("查询列 "+column, err)
	}
	defer rows.Close()
	out := make([]any, 0)
	for rows.Next() {
		var v any
		if err := rows.Scan(&v); err != nil {
			return nil, wrapError("扫描列 "+column, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Update 按当前条件更新记录，返回受影响行数。为避免误更新全表，必须至少有一个条件。
func (q *Query[T]) Update(ctx context.Context, values map[string]any) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	if len(q.where) == 0 {
		return 0, errors.New("orm: 拒绝执行无条件的 Update")
	}
	if len(values) == 0 {
		return 0, errors.New("orm: Update 至少需要一个字段")
	}
	sets := make([]string, 0, len(values))
	args := make([]any, 0, len(values)+len(q.where))
	// 固定顺序，便于测试与日志阅读。
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		col, err := q.resolveColumn(k)
		if err != nil {
			return 0, err
		}
		sets = append(sets, quoteIdent(col)+" = ?")
		args = append(args, normalizeValue(values[k]))
	}
	where, whereArgs := q.whereSQL()
	args = append(args, whereArgs...)
	sqlText := "UPDATE " + quoteIdent(q.m.table) + " SET " + strings.Join(sets, ", ")
	if where != "" {
		sqlText += " WHERE " + where
	}
	res, err := q.db.exec.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return 0, wrapError("更新 "+q.m.table, err)
	}
	return res.RowsAffected()
}

// Delete 按当前条件删除记录：有 deleted_at 字段时执行软删除。
func (q *Query[T]) Delete(ctx context.Context) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	if len(q.where) == 0 {
		return 0, errors.New("orm: 拒绝执行无条件的 Delete")
	}
	where, args := q.whereSQL()
	if q.m.deleted != nil {
		now := time.Now().Unix()
		args = append([]any{now}, args...)
		sqlText := "UPDATE " + quoteIdent(q.m.table) + " SET " + quoteIdent(q.m.deleted.column) + " = ?"
		if where != "" {
			sqlText += " WHERE " + where
		}
		res, err := q.db.exec.ExecContext(ctx, sqlText, args...)
		if err != nil {
			return 0, wrapError("软删除 "+q.m.table, err)
		}
		return res.RowsAffected()
	}
	sqlText := "DELETE FROM " + quoteIdent(q.m.table)
	if where != "" {
		sqlText += " WHERE " + where
	}
	res, err := q.db.exec.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return 0, wrapError("删除 "+q.m.table, err)
	}
	return res.RowsAffected()
}

// ForceDelete 忽略软删除，直接物理删除记录。
func (q *Query[T]) ForceDelete(ctx context.Context) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	if len(q.where) == 0 {
		return 0, errors.New("orm: 拒绝执行无条件的 ForceDelete")
	}
	where, args := q.whereSQL()
	sqlText := "DELETE FROM " + quoteIdent(q.m.table)
	if where != "" {
		sqlText += " WHERE " + where
	}
	res, err := q.db.exec.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return 0, wrapError("物理删除 "+q.m.table, err)
	}
	return res.RowsAffected()
}

// Page 是分页结果。
type Page[T any] struct {
	Items    []T
	Total    int64
	Page     int
	PerPage  int
	LastPage int
}

// Paginate 按页码与每页数量查询。
func (q *Query[T]) Paginate(ctx context.Context, page, perPage int) (*Page[T], error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 15
	}
	if perPage > 200 {
		perPage = 200
	}
	total, err := q.Count(ctx)
	if err != nil {
		return nil, err
	}
	last := int((total + int64(perPage) - 1) / int64(perPage))
	if last < 1 {
		last = 1
	}
	if page > last {
		page = last
	}
	items, err := q.clone().Limit(perPage).Offset((page - 1) * perPage).Get(ctx)
	if err != nil {
		return nil, err
	}
	return &Page[T]{Items: items, Total: total, Page: page, PerPage: perPage, LastPage: last}, nil
}

// SQL 返回当前查询的 SQL 与参数，便于调试。
func (q *Query[T]) SQL() (string, []any) {
	return q.selectSQL(true)
}

func normalizeValue(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.Unix()
	case *time.Time:
		if x == nil {
			return nil
		}
		return x.Unix()
	case bool:
		if x {
			return 1
		}
		return 0
	case sql.NullString:
		if !x.Valid {
			return nil
		}
		return x.String
	case sql.NullInt64:
		if !x.Valid {
			return nil
		}
		return x.Int64
	case sql.NullFloat64:
		if !x.Valid {
			return nil
		}
		return x.Float64
	default:
		return v
	}
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
