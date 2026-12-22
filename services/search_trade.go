package services

import (
	"context"
	"math"
	"strconv"
	"strings"
)

func (f ProductFilter) keywords() []string {
	keys := []string{f.Query}
	for group := range strings.SplitSeq(f.Synonyms, ";") {
		items := strings.Split(group, ",")
		for _, k := range items {
			if strings.EqualFold(strings.TrimSpace(k), f.Query) {
				for _, item := range items {
					if item = strings.TrimSpace(item); item != "" && len(keys) < 16 {
						keys = append(keys, item)
					}
				}
				return keys
			}
		}
	}
	return keys
}
func (f ProductFilter) numeric(column string) (string, []any) {
	if f.Range == "" || f.Min == "" && f.Max == "" {
		return "", nil
	}
	lo, hi := -math.MaxFloat64, math.MaxFloat64
	var e error
	if f.Min != "" {
		lo, e = strconv.ParseFloat(f.Min, 64)
	}
	if e == nil && f.Max != "" {
		hi, e = strconv.ParseFloat(f.Max, 64)
	}
	if e != nil || !(lo <= hi) {
		return " AND 0", nil
	}
	// JSON 数字校验可避免 SQLite 将没有单位换算规则的值当成零。
	q := ` AND EXISTS(SELECT 1 FROM json_each('['||replace(json_quote(replace(` + column + `,char(92),char(65533))),'\n','","')||']') x WHERE substr(x.value,1,instr(x.value,'='))=?||'=' AND CASE WHEN json_valid(substr(x.value,instr(x.value,'=')+1)) THEN json_type(substr(x.value,instr(x.value,'=')+1)) IN ('integer','real') AND CAST(substr(x.value,instr(x.value,'=')+1) AS REAL) BETWEEN ? AND ? ELSE 0 END)`
	return q, []any{f.Range, lo, hi}
}
func (s *Products) Suggestions(ctx context.Context, en bool) ([]string, error) {
	column := "name"
	if en {
		column = "en_name"
	}
	rows, e := s.db.QueryContext(ctx, "SELECT DISTINCT "+column+" FROM products WHERE status='published' AND "+column+"<>'' ORDER BY 1 LIMIT 200")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			return nil, e
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
