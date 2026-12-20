package orm

import (
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"
)

// field 描述结构体字段与数据库列的映射关系。
type field struct {
	name    string // Go 字段名
	column  string // 数据库列名
	index   int
	typ     reflect.Type
	pk      bool
	auto    bool
	created bool
	updated bool
	deleted bool
}

// meta 是某个模型的映射元数据（缓存复用）。
type meta struct {
	table    string
	fields   []*field
	byColumn map[string]*field
	pk       *field
	created  *field
	updated  *field
	deleted  *field
}

var metaCache sync.Map // reflect.Type -> *meta

// TableNamer 允许模型自定义表名。
type TableNamer interface {
	TableName() string
}

func structType[T any]() reflect.Type {
	t := reflect.TypeOf((*T)(nil)).Elem()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		panic("orm: 模型必须是结构体或结构体指针，实际为 " + t.String())
	}
	return t
}

func modelMeta[T any]() *meta {
	t := structType[T]()
	if cached, ok := metaCache.Load(t); ok {
		return cached.(*meta)
	}
	m := buildMeta(t)
	actual, _ := metaCache.LoadOrStore(t, m)
	return actual.(*meta)
}

func buildMeta(t reflect.Type) *meta {
	m := &meta{
		table:    tableName(t),
		fields:   make([]*field, 0, t.NumField()),
		byColumn: map[string]*field{},
	}
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" { // 非导出字段
			continue
		}
		if sf.Anonymous {
			// 只支持匿名字段为内嵌结构体时展开；本项目模型没有嵌入，保持简单并跳过。
			if sf.Type.Kind() == reflect.Struct {
				continue
			}
		}
		tag := sf.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if ormTag := sf.Tag.Get("orm"); ormTag == "-" || strings.Contains(","+ormTag+",", ",-,") {
			continue
		}
		column := tag
		if idx := strings.IndexByte(column, ','); idx >= 0 {
			column = column[:idx]
		}
		column = strings.TrimSpace(column)
		if column == "" {
			column = snakeCase(sf.Name)
		}
		f := &field{
			name:   sf.Name,
			column: column,
			index:  i,
			typ:    sf.Type,
		}
		opts := parseOptions(sf.Tag.Get("orm"))
		opts = append(opts, parseOptions(tag)...)
		for _, opt := range opts {
			switch strings.ToLower(opt) {
			case "pk", "primary", "primary_key":
				f.pk = true
			case "auto", "autoincrement", "auto_increment":
				f.auto = true
			case "created", "created_at":
				f.created = true
			case "updated", "updated_at":
				f.updated = true
			case "deleted", "deleted_at":
				f.deleted = true
			}
		}
		// 约定优于配置：id 主键、created_at/updated_at 时间戳、deleted_at 软删除。
		if column == "id" && isInteger(f.typ) {
			f.pk = true
			f.auto = true
		}
		if isTime(f.typ) {
			switch column {
			case "created_at":
				f.created = true
			case "updated_at":
				f.updated = true
			case "deleted_at":
				f.deleted = true
			}
		}
		m.fields = append(m.fields, f)
		m.byColumn[column] = f
		if f.pk && m.pk == nil {
			m.pk = f
		}
		if f.created {
			m.created = f
		}
		if f.updated {
			m.updated = f
		}
		if f.deleted {
			m.deleted = f
		}
	}
	if m.pk == nil {
		panic("orm: 模型 " + t.String() + " 缺少主键（id 字段或 orm:\"pk\"）")
	}
	return m
}

func parseOptions(tag string) []string {
	if strings.TrimSpace(tag) == "" {
		return nil
	}
	parts := strings.Split(tag, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func tableName(t reflect.Type) string {
	// 优先使用值接收者或指针接收者的 TableName 方法。
	if v, ok := reflect.New(t).Interface().(TableNamer); ok {
		if name := strings.TrimSpace(v.TableName()); name != "" {
			return name
		}
	}
	return pluralize(snakeCase(t.Name()))
}

func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func pluralize(s string) string {
	switch {
	case s == "":
		return s
	case strings.HasSuffix(s, "y") && len(s) > 1:
		prev := s[len(s)-2]
		if !strings.ContainsRune("aeiou", rune(prev)) {
			return s[:len(s)-1] + "ies"
		}
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"),
		strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}

func isInteger(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

func isTime(t reflect.Type) bool {
	return t == reflect.TypeOf(time.Time{}) || t == reflect.TypeOf(&time.Time{})
}

func (m *meta) columnNames() []string {
	out := make([]string, 0, len(m.fields))
	for _, f := range m.fields {
		out = append(out, f.column)
	}
	return out
}
