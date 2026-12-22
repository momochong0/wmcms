package plugins

import (
	"context"
	"database/sql"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/validation"
)

func Live(k string) bool {
	switch k {
	case "documents", "quality", "batch", "quotes", "content", "analytics", "images", "search", "videos", "studio", "locales", "assistant", "transfer":
		return true
	}
	return false
}
func (e Extension) Live() bool { return Live(e.Key) }
func (r *Registry) Snapshot(ctx context.Context) map[string]bool {
	m := map[string]bool{}
	for k, v := range r.Enabled {
		m[k] = v
	}
	rows, e := r.DB.QueryContext(ctx, "SELECT name,enabled FROM plugin_state")
	if e != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var value bool
		if rows.Scan(&name, &value) == nil && Live(name) {
			m[name] = value
		}
	}
	return m
}
func (r *Registry) Switch(ctx context.Context, name, action string) error {
	if !Live(name) {
		return validation.Errors{"plugin": "此扩展需要在部署配置中修改"}
	}
	switch action {
	case "enable", "disable":
		_, e := r.DB.ExecContext(ctx, "INSERT OR REPLACE INTO plugin_state(name,enabled) VALUES(?,?)", name, action == "enable")
		return e
	case "reset":
		_, e := r.DB.ExecContext(ctx, "DELETE FROM plugin_state WHERE name=?", name)
		return e
	}
	return validation.Errors{"action": "无效的插件操作"}
}
func Active(c *webman.Context, key string) bool {
	r := webman.MustResolve[*Registry]()
	if !Live(key) {
		return r.Enabled[key]
	}
	var on bool
	e := r.DB.QueryRowContext(c.Request.Context(), "SELECT enabled FROM plugin_state WHERE name=?", key).Scan(&on)
	if e == sql.ErrNoRows {
		return r.Enabled[key]
	}
	return e == nil && on
}
func Gate(key string, h webman.Handler) webman.Handler {
	return func(c *webman.Context) error {
		if !Active(c, key) {
			return webman.NotFound("扩展未启用")
		}
		return h(c)
	}
}
