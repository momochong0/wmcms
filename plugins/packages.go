package plugins

import (
	"context"
	"encoding/json"
	"github.com/momochong0/wmcms/validation"
	"regexp"
	"strings"
)

// 声明式扩展只允许安装文本公告与站内链接，升级保留开关。
type Package struct {
	Name       string
	Version    int
	Text, Link string
	Enabled    bool `json:"-"`
}

func (r *Registry) Packages(ctx context.Context, public bool) ([]Package, error) {
	rows, e := r.DB.QueryContext(ctx, "SELECT body,enabled FROM plugin_packages WHERE enabled OR NOT ? ORDER BY name", public)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Package
	for rows.Next() {
		var v Package
		var raw string
		if e = rows.Scan(&raw, &v.Enabled); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (r *Registry) Install(ctx context.Context, name, action, raw string) error {
	if action == "on" || action == "off" {
		_, e := r.DB.ExecContext(ctx, "UPDATE plugin_packages SET enabled=? WHERE name=?", action == "on", name)
		return e
	}
	var p Package
	if len(raw) > 16000 || json.Unmarshal([]byte(raw), &p) != nil || !regexp.MustCompile("^[a-z][a-z0-9-]{1,48}$").MatchString(p.Name) || p.Version < 1 || strings.TrimSpace(p.Text) == "" || !regexp.MustCompile("^/[a-zA-Z0-9_-][a-zA-Z0-9_/-]*$").MatchString(p.Link) {
		return validation.Errors{"manifest": "请核对公告包名称、正整数版本、文字与站内路径"}
	}
	res, e := r.DB.ExecContext(ctx, "INSERT INTO plugin_packages(name,version,body,enabled) VALUES(?,?,?,0) ON CONFLICT(name) DO UPDATE SET version=excluded.version,body=excluded.body WHERE excluded.version>plugin_packages.version", p.Name, p.Version, raw)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return validation.Errors{"version": "只能安装更高版本"}
	}
	return nil
}
