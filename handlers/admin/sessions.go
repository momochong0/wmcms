package admin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

// SessionsIndex 展示当前活跃的登录会话（管理员可查看全部用户设备，普通用户仅本人）。
func (h *Handler) SessionsIndex(c *webman.Context) error {
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	if h.sessions == nil {
		return webman.NotFound("会话服务不可用")
	}
	ctx := c.Request.Context()
	currentID := middleware.SessionTrackingID(c)
	rows := make([]services.SessionRow, 0)
	if user.IsAdmin() {
		list, err := h.sessions.ListActiveAll(ctx, 100)
		if err != nil {
			return err
		}
		rows = list
	} else {
		list, err := h.sessions.ListActive(ctx, user.ID)
		if err != nil {
			return err
		}
		for _, s := range list {
			rows = append(rows, services.SessionRow{Session: s, UserName: user.Name, UserEmail: user.Email})
		}
	}
	for i := range rows {
		rows[i].Current = rows[i].Session.ID == currentID && rows[i].Session.UserID == user.ID
	}
	active, err := h.sessions.CountActive(ctx)
	if err != nil {
		return err
	}
	return h.render.Admin(c, http.StatusOK, "sessions", render.Data{
		"PageTitle":     "登录会话",
		"ActiveNav":     "sessions",
		"Sessions":      rows,
		"ActiveCount":   active,
		"IsAdmin":       user.IsAdmin(),
		"CurrentUserID": user.ID,
	})
}

// SessionRevoke 强制下线指定会话（管理员可下线任意会话，普通用户只能下线本人其他设备）。
func (h *Handler) SessionRevoke(c *webman.Context) error {
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	if h.sessions == nil {
		return webman.NotFound("会话服务不可用")
	}
	id := strings.TrimSpace(c.Param("id"))
	ctx := c.Request.Context()
	rec, err := h.sessions.Get(ctx, id)
	if err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return h.flash(c, "/admin/sessions", middleware.FlashError, "会话不存在或已失效")
		}
		return err
	}
	if !user.IsAdmin() && rec.UserID != user.ID {
		return h.flash(c, "/admin/sessions", middleware.FlashError, "无权下线其他用户的会话")
	}
	if id == middleware.SessionTrackingID(c) {
		return h.flash(c, "/admin/sessions", middleware.FlashError, "不能强制下线当前会话，请使用退出登录")
	}
	if err := h.sessions.Revoke(ctx, id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return h.flash(c, "/admin/sessions", middleware.FlashError, "会话不存在或已失效")
		}
		return err
	}
	h.recordAudit(c, user, "session.revoke", "强制下线用户 #"+itoa(rec.UserID)+" 的会话", "session", nil)
	h.logInfo("管理员 #%d 强制下线会话 %s（用户 #%d）", user.ID, id, rec.UserID)
	return h.flash(c, "/admin/sessions", middleware.FlashSuccess, "已强制下线该设备的会话")
}
