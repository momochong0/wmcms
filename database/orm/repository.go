package orm

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"
)

// 模型可选实现的钩子接口。钩子返回错误会中止操作（After* 钩子的错误会返回给调用方）。
type BeforeCreater interface {
	BeforeCreate(ctx context.Context) error
}
type AfterCreater interface {
	AfterCreate(ctx context.Context) error
}
type BeforeUpdater interface {
	BeforeUpdate(ctx context.Context) error
}
type AfterUpdater interface {
	AfterUpdate(ctx context.Context) error
}
type BeforeDeleter interface {
	BeforeDelete(ctx context.Context) error
}
type AfterDeleter interface {
	AfterDelete(ctx context.Context) error
}

// Repository 是泛型 CRUD 仓库。
type Repository[T any] struct {
	db *DB
	m  *meta
}

func newRepository[T any](db *DB) *Repository[T] {
	return &Repository[T]{db: db, m: modelMeta[T]()}
}

// Query 返回绑定该模型的查询构造器。
func (r *Repository[T]) Query() *Query[T] { return newQuery[T](r.db) }

// Create 插入记录：自动填充主键与 created_at/updated_at。
func (r *Repository[T]) Create(ctx context.Context, model *T) error {
	if model == nil {
		return errors.New("orm: Create 的模型不能为空")
	}
	if h, ok := any(model).(BeforeCreater); ok {
		if err := h.BeforeCreate(ctx); err != nil {
			return err
		}
	}
	v := reflect.ValueOf(model).Elem()
	now := time.Now()
	if r.m.created != nil && v.Field(r.m.created.index).IsZero() {
		setTimeField(v.Field(r.m.created.index), now)
	}
	if r.m.updated != nil && v.Field(r.m.updated.index).IsZero() {
		setTimeField(v.Field(r.m.updated.index), now)
	}

	columns := make([]string, 0, len(r.m.fields))
	marks := make([]string, 0, len(r.m.fields))
	args := make([]any, 0, len(r.m.fields))
	for _, f := range r.m.fields {
		if f.pk && f.auto {
			if isZeroValue(v.Field(f.index)) {
				continue
			}
		}
		columns = append(columns, quoteIdent(f.column))
		marks = append(marks, "?")
		args = append(args, fieldValue(f, v))
	}
	sqlText := "INSERT INTO " + quoteIdent(r.m.table) + " (" + strings.Join(columns, ", ") +
		") VALUES (" + strings.Join(marks, ", ") + ")"
	res, err := r.db.exec.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return wrapError("创建 "+r.m.table, err)
	}
	if r.m.pk != nil && r.m.pk.auto {
		if id, err := res.LastInsertId(); err == nil {
			setPK(r.m, v, id)
		}
	}
	if h, ok := any(model).(AfterCreater); ok {
		if err := h.AfterCreate(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Update 按主键全量更新记录，并自动刷新 updated_at。
func (r *Repository[T]) Update(ctx context.Context, model *T) error {
	if model == nil {
		return errors.New("orm: Update 的模型不能为空")
	}
	if h, ok := any(model).(BeforeUpdater); ok {
		if err := h.BeforeUpdate(ctx); err != nil {
			return err
		}
	}
	v := reflect.ValueOf(model).Elem()
	id, ok := pkValue(r.m, v)
	if !ok {
		return errors.New("orm: Update 需要非零主键")
	}
	if r.m.updated != nil {
		setTimeField(v.Field(r.m.updated.index), time.Now())
	}
	sets := make([]string, 0, len(r.m.fields)-1)
	args := make([]any, 0, len(r.m.fields))
	for _, f := range r.m.fields {
		if f.pk {
			continue
		}
		sets = append(sets, quoteIdent(f.column)+" = ?")
		args = append(args, fieldValue(f, v))
	}
	args = append(args, id)
	sqlText := "UPDATE " + quoteIdent(r.m.table) + " SET " + strings.Join(sets, ", ") +
		" WHERE " + quoteIdent(r.m.pk.column) + " = ?"
	res, err := r.db.exec.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return wrapError("更新 "+r.m.table, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if h, ok := any(model).(AfterUpdater); ok {
		if err := h.AfterUpdate(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Save 根据主键是否为零自动选择 Create 或 Update。
func (r *Repository[T]) Save(ctx context.Context, model *T) error {
	if model == nil {
		return errors.New("orm: Save 的模型不能为空")
	}
	v := reflect.ValueOf(model).Elem()
	if _, ok := pkValue(r.m, v); ok {
		return r.Update(ctx, model)
	}
	return r.Create(ctx, model)
}

// Find 按主键查询（默认排除软删除记录）。
func (r *Repository[T]) Find(ctx context.Context, id any) (*T, error) {
	return r.Query().WhereEq(r.m.pk.column, id).First(ctx)
}

// FindWithDeleted 按主键查询，包含软删除记录。
func (r *Repository[T]) FindWithDeleted(ctx context.Context, id any) (*T, error) {
	return r.Query().WithDeleted().WhereEq(r.m.pk.column, id).First(ctx)
}

// Delete 按主键删除：模型含 deleted_at 时软删除。
func (r *Repository[T]) Delete(ctx context.Context, model *T) error {
	if model == nil {
		return errors.New("orm: Delete 的模型不能为空")
	}
	if h, ok := any(model).(BeforeDeleter); ok {
		if err := h.BeforeDelete(ctx); err != nil {
			return err
		}
	}
	v := reflect.ValueOf(model).Elem()
	id, ok := pkValue(r.m, v)
	if !ok {
		return errors.New("orm: Delete 需要非零主键")
	}
	var (
		n   int64
		err error
	)
	if r.m.deleted != nil {
		n, err = r.Query().WhereEq(r.m.pk.column, id).Delete(ctx)
	} else {
		n, err = r.Query().WithDeleted().WhereEq(r.m.pk.column, id).ForceDelete(ctx)
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if h, ok := any(model).(AfterDeleter); ok {
		if err := h.AfterDelete(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ForceDelete 按主键物理删除记录（包含已软删除记录）。
func (r *Repository[T]) ForceDelete(ctx context.Context, model *T) error {
	if model == nil {
		return errors.New("orm: ForceDelete 的模型不能为空")
	}
	v := reflect.ValueOf(model).Elem()
	id, ok := pkValue(r.m, v)
	if !ok {
		return errors.New("orm: ForceDelete 需要非零主键")
	}
	n, err := r.Query().WithDeleted().WhereEq(r.m.pk.column, id).ForceDelete(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Restore 恢复一条软删除记录。
func (r *Repository[T]) Restore(ctx context.Context, model *T) error {
	if r.m.deleted == nil {
		return errors.New("orm: 该模型不支持软删除")
	}
	if model == nil {
		return errors.New("orm: Restore 的模型不能为空")
	}
	v := reflect.ValueOf(model).Elem()
	id, ok := pkValue(r.m, v)
	if !ok {
		return errors.New("orm: Restore 需要非零主键")
	}
	sqlText := "UPDATE " + quoteIdent(r.m.table) + " SET " + quoteIdent(r.m.deleted.column) +
		" = NULL WHERE " + quoteIdent(r.m.pk.column) + " = ?"
	res, err := r.db.exec.ExecContext(ctx, sqlText, id)
	if err != nil {
		return wrapError("恢复 "+r.m.table, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if fv := v.Field(r.m.deleted.index); fv.Kind() == reflect.Pointer {
		fv.Set(reflect.Zero(fv.Type()))
	}
	return nil
}

// Table 返回模型对应的表名。
func (r *Repository[T]) Table() string { return r.m.table }

// PrimaryKey 返回主键列名。
func (r *Repository[T]) PrimaryKey() string {
	if r.m.pk == nil {
		return ""
	}
	return r.m.pk.column
}

// Exists 按主键判断记录是否存在（默认排除软删除记录）。
func (r *Repository[T]) Exists(ctx context.Context, id any) (bool, error) {
	n, err := r.Query().WhereEq(r.m.pk.column, id).Count(ctx)
	return n > 0, err
}

func setTimeField(fv reflect.Value, t time.Time) {
	switch fv.Type() {
	case reflect.TypeOf(time.Time{}):
		fv.Set(reflect.ValueOf(t))
	case reflect.TypeOf(&time.Time{}):
		fv.Set(reflect.ValueOf(&t))
	}
}
