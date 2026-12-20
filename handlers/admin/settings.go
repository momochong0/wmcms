package admin

import (
	"net/http"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/events"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) renderSettings(c *webman.Context, status int, values map[string]string, errs map[string]string) error {
	if errs == nil {
		errs = map[string]string{}
	}
	full := make(map[string]string, len(services.DefaultSettings))
	for k, v := range services.DefaultSettings {
		full[k] = v
	}
	for k, v := range values {
		full[k] = v
	}
	return h.render.Admin(c, status, "settings", render.Data{
		"PageTitle": "站点设置",
		"ActiveNav": "settings",
		"Values":    full,
		"Errors":    errs,
		"HasErrors": len(errs) > 0,
	})
}

// SettingsIndex 显示站点设置表单（仅管理员可访问，权限由路由中间件保证）。
func (h *Handler) SettingsIndex(c *webman.Context) error {
	values, err := h.settings.All(c.Request.Context())
	if err != nil {
		return err
	}
	return h.renderSettings(c, http.StatusOK, values, nil)
}

// SettingsUpdate 校验并保存站点设置。
func (h *Handler) SettingsUpdate(c *webman.Context) error {
	ctx := c.Request.Context()
	values := make(map[string]string, len(services.SettingKeys))
	for _, k := range services.SettingKeys {
		values[k] = c.Post(k)
	}
	if err := h.settings.SetMany(ctx, values); err != nil {
		if verrs, ok := validationErrors(err); ok {
			return h.renderSettings(c, http.StatusUnprocessableEntity, values, fieldErrors(verrs))
		}
		return err
	}
	if h.events != nil {
		h.events.Emit(events.SettingsUpdated, events.SettingsEvent{Keys: append([]string(nil), services.SettingKeys...), At: time.Now()})
	}
	if u := h.currentUser(c); u != nil {
		h.logInfo("后台更新站点设置: 操作人 #%d %s", u.ID, u.Email)
	}
	h.recordAudit(c, h.currentUser(c), "settings.update", "更新站点设置（共 "+itoa(int64(len(services.SettingKeys)))+" 项）", "settings", nil)
	return h.flash(c, "/admin/settings", middleware.FlashSuccess, "站点设置已保存")
}
