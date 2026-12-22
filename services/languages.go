package services

import (
	"context"
	"strings"
)

func (s *Products) Languages(ctx context.Context) ([]string, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT lang FROM translations UNION SELECT lang FROM local_seo WHERE published ORDER BY lang")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var k string
		if e = rows.Scan(&k); e != nil {
			return nil, e
		}
		list = append(list, k)
	}
	return list, rows.Err()
}
func (s *Products) Words(ctx context.Context, lang string) (map[string]string, error) {
	out := map[string]string{}
	if lang == "" {
		return out, nil
	}
	rows, e := s.db.QueryContext(ctx, "SELECT source,target FROM translations WHERE lang=?", lang)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if e = rows.Scan(&k, &v); e != nil {
			return nil, e
		}
		out[k] = v
	}
	return out, rows.Err()
}
func (s *Products) Word(ctx context.Context, lang, source, target string) error {
	source = strings.TrimSpace(source)
	target = strings.TrimSpace(target)
	if !localePattern.MatchString(lang) || source == "" || len(source) > 40000 || len(target) > 40000 {
		return ValidationErrors{"word": "请检查语言代码及原文，单条翻译最多 40000 字节"}
	}
	if target == "" {
		_, e := s.db.ExecContext(ctx, "DELETE FROM translations WHERE lang=? AND source=?", lang, source)
		return e
	}
	_, e := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO translations(lang,source,target) VALUES(?,?,?)", lang, source, target)
	return e
}
