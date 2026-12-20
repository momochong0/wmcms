package orm

import (
	"database/sql"
	"fmt"
	"reflect"
	"time"
)

// scanPlan 把查询结果的列映射到结构体字段，并负责类型转换。
type scanPlan struct {
	fields  []*field
	dests   []any
	setters []func(reflect.Value)
}

func buildScanPlan(m *meta, columns []string) (*scanPlan, error) {
	plan := &scanPlan{
		fields:  make([]*field, 0, len(columns)),
		dests:   make([]any, 0, len(columns)),
		setters: make([]func(reflect.Value), 0, len(columns)),
	}
	for _, col := range columns {
		f, ok := m.byColumn[col]
		if !ok {
			return nil, fmt.Errorf("orm: 查询结果包含未映射的列 %q", col)
		}
		dest, setter, err := scannerFor(f)
		if err != nil {
			return nil, err
		}
		plan.fields = append(plan.fields, f)
		plan.dests = append(plan.dests, dest)
		plan.setters = append(plan.setters, setter)
	}
	return plan, nil
}

func scannerFor(f *field) (any, func(reflect.Value), error) {
	t := f.typ
	switch {
	case t == reflect.TypeOf(time.Time{}):
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) {
			if n.Valid {
				v.Field(f.index).Set(reflect.ValueOf(time.Unix(n.Int64, 0).Local()))
			} else {
				v.Field(f.index).Set(reflect.Zero(t))
			}
		}, nil
	case t == reflect.TypeOf(&time.Time{}):
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) {
			if n.Valid {
				tm := time.Unix(n.Int64, 0).Local()
				v.Field(f.index).Set(reflect.ValueOf(&tm))
			} else {
				v.Field(f.index).Set(reflect.Zero(t))
			}
		}, nil
	case t.Kind() == reflect.Bool:
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) {
			v.Field(f.index).SetBool(n.Valid && n.Int64 != 0)
		}, nil
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64:
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) {
			if n.Valid {
				v.Field(f.index).SetInt(n.Int64)
			} else {
				v.Field(f.index).SetInt(0)
			}
		}, nil
	case t.Kind() >= reflect.Uint && t.Kind() <= reflect.Uint64:
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) {
			if n.Valid {
				v.Field(f.index).SetUint(uint64(n.Int64))
			} else {
				v.Field(f.index).SetUint(0)
			}
		}, nil
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		n := new(sql.NullFloat64)
		return n, func(v reflect.Value) {
			if n.Valid {
				v.Field(f.index).SetFloat(n.Float64)
			} else {
				v.Field(f.index).SetFloat(0)
			}
		}, nil
	case t.Kind() == reflect.String:
		n := new(sql.NullString)
		return n, func(v reflect.Value) {
			if n.Valid {
				v.Field(f.index).SetString(n.String)
			} else {
				v.Field(f.index).SetString("")
			}
		}, nil
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		b := new([]byte)
		return b, func(v reflect.Value) {
			if *b == nil {
				v.Field(f.index).Set(reflect.Zero(t))
			} else {
				v.Field(f.index).SetBytes(*b)
			}
		}, nil
	case t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.String:
		n := new(sql.NullString)
		return n, func(v reflect.Value) {
			if n.Valid {
				s := n.String
				v.Field(f.index).Set(reflect.ValueOf(&s))
			} else {
				v.Field(f.index).Set(reflect.Zero(t))
			}
		}, nil
	case t.Kind() == reflect.Pointer && isInteger(t.Elem()):
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) {
			if n.Valid {
				p := reflect.New(t.Elem())
				p.Elem().SetInt(n.Int64)
				v.Field(f.index).Set(p)
			} else {
				v.Field(f.index).Set(reflect.Zero(t))
			}
		}, nil
	case t == reflect.TypeOf(sql.NullString{}):
		n := new(sql.NullString)
		return n, func(v reflect.Value) { v.Field(f.index).Set(reflect.ValueOf(*n)) }, nil
	case t == reflect.TypeOf(sql.NullInt64{}):
		n := new(sql.NullInt64)
		return n, func(v reflect.Value) { v.Field(f.index).Set(reflect.ValueOf(*n)) }, nil
	case t == reflect.TypeOf(sql.NullFloat64{}):
		n := new(sql.NullFloat64)
		return n, func(v reflect.Value) { v.Field(f.index).Set(reflect.ValueOf(*n)) }, nil
	case t == reflect.TypeOf(sql.NullBool{}):
		n := new(sql.NullBool)
		return n, func(v reflect.Value) { v.Field(f.index).Set(reflect.ValueOf(*n)) }, nil
	case t.Kind() == reflect.Interface:
		var a any
		return &a, func(v reflect.Value) {
			if a == nil {
				v.Field(f.index).Set(reflect.Zero(t))
			} else {
				v.Field(f.index).Set(reflect.ValueOf(a))
			}
		}, nil
	default:
		return nil, nil, fmt.Errorf("orm: 字段 %s 的类型 %s 不支持自动扫描", f.name, t)
	}
}

// fieldValue 把结构体字段转换为可传给 database/sql 的值。
func fieldValue(f *field, v reflect.Value) any {
	fv := v.Field(f.index)
	switch {
	case f.typ == reflect.TypeOf(time.Time{}):
		t := fv.Interface().(time.Time)
		return t.Unix()
	case f.typ == reflect.TypeOf(&time.Time{}):
		if fv.IsNil() {
			return nil
		}
		return fv.Interface().(*time.Time).Unix()
	case f.typ.Kind() == reflect.Bool:
		if fv.Bool() {
			return 1
		}
		return 0
	case f.typ.Kind() >= reflect.Int && f.typ.Kind() <= reflect.Int64:
		return fv.Int()
	case f.typ.Kind() >= reflect.Uint && f.typ.Kind() <= reflect.Uint64:
		return fv.Uint()
	case f.typ.Kind() == reflect.Float32 || f.typ.Kind() == reflect.Float64:
		return fv.Float()
	case f.typ.Kind() == reflect.String:
		return fv.String()
	case f.typ.Kind() == reflect.Slice && f.typ.Elem().Kind() == reflect.Uint8:
		if fv.IsNil() {
			return nil
		}
		return fv.Bytes()
	case f.typ.Kind() == reflect.Pointer:
		if fv.IsNil() {
			return nil
		}
		switch f.typ.Elem().Kind() {
		case reflect.String:
			return fv.Elem().String()
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return fv.Elem().Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return fv.Elem().Uint()
		case reflect.Bool:
			if fv.Elem().Bool() {
				return 1
			}
			return 0
		}
	case f.typ == reflect.TypeOf(sql.NullString{}):
		n := fv.Interface().(sql.NullString)
		if !n.Valid {
			return nil
		}
		return n.String
	case f.typ == reflect.TypeOf(sql.NullInt64{}):
		n := fv.Interface().(sql.NullInt64)
		if !n.Valid {
			return nil
		}
		return n.Int64
	case f.typ == reflect.TypeOf(sql.NullFloat64{}):
		n := fv.Interface().(sql.NullFloat64)
		if !n.Valid {
			return nil
		}
		return n.Float64
	case f.typ == reflect.TypeOf(sql.NullBool{}):
		n := fv.Interface().(sql.NullBool)
		if !n.Valid {
			return nil
		}
		if n.Bool {
			return 1
		}
		return 0
	}
	return fv.Interface()
}

func isZeroValue(v reflect.Value) bool {
	return v.IsZero()
}

func setPK(m *meta, v reflect.Value, id int64) {
	if m.pk == nil {
		return
	}
	fv := v.Field(m.pk.index)
	switch fv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		fv.SetInt(id)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		fv.SetUint(uint64(id))
	}
}

func pkValue(m *meta, v reflect.Value) (any, bool) {
	if m.pk == nil {
		return nil, false
	}
	fv := v.Field(m.pk.index)
	if isZeroValue(fv) {
		return nil, false
	}
	switch fv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fv.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return fv.Uint(), true
	case reflect.String:
		// 支持字符串主键（如会话跟踪 ID、UUID）。
		if fv.String() == "" {
			return nil, false
		}
		return fv.String(), true
	}
	return nil, false
}
