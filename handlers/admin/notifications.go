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

// NotificationsIndex 展示当前登录用户的站内通知列表。
func (h *Handler) NotificationsIndex(c *webman.Context) error {
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	if h.notifications == nil {
		return webman.NotFound("通知服务不可用")
	}
	filter := strings.TrimSpace(c.Query("filter"))
	unreadOnly := filter == "unread"
	page := c.QueryInt("page", 1)
	pgData, err := h.notifications.Paginate(c.Request.Context(), user.ID, unreadOnly, page, 15)
	if err != nil {
		return err
	}
	page = pgData.Page
	base := "/admin/notifications"
	if unreadOnly {
		base += "?filter=unread"
	}
	pages := render.Paginate(base, pgData.Page, pgData.PerPage, pgData.Total)
	if pages.Page != pgData.Page {
		pgData, err = h.notifications.Paginate(c.Request.Context(), user.ID, unreadOnly, pages.Page, 15)
		if err != nil {
			return err
		}
		pages = render.Paginate(base, pgData.Page, pgData.PerPage, pgData.Total)
	}
	unread, _ := h.notifications.UnreadCount(c.Request.Context(), user.ID)
	return h.render.Admin(c, http.StatusOK, "notifications", render.Data{
		"PageTitle":     "站内通知",
		"ActiveNav":     "notifications",
		"Notifications": pgData.Items,
		"Pagination":    pages,
		"UnreadOnly":    unreadOnly,
		"UnreadCount":   unread,
	})
}

// NotificationsReadAll 把当前用户的全部未读通知标为已读。
func (h *Handler) NotificationsReadAll(c *webman.Context) error {
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	if h.notifications == nil {
		return webman.NotFound("通知服务不可用")
	}
	n, err := h.notifications.MarkAllRead(c.Request.Context(), user.ID)
	if err != nil {
		return err
	}
	return h.flash(c, "/admin/notifications", middleware.FlashSuccess, "已将 "+itoa(n)+" 条通知标为已读")
}

// NotificationRead 将当前用户的一条通知标为已读。
func (h *Handler) NotificationRead(c *webman.Context) error {
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	if h.notifications == nil {
		return webman.NotFound("通知服务不可用")
	}
	id, ok := parseID(c.Param("id"))
	if !ok {
		return h.flash(c, "/admin/notifications", middleware.FlashError, "通知不存在")
	}
	if err := h.notifications.MarkRead(c.Request.Context(), user.ID, id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return h.flash(c, "/admin/notifications", middleware.FlashError, "通知不存在或已被删除")
		}
		return err
	}
	return h.flash(c, "/admin/notifications", middleware.FlashSuccess, "通知已标为已读")
}

// NotificationDelete 删除当前用户的一条通知。
func (h *Handler) NotificationDelete(c *webman.Context) error {
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	if h.notifications == nil {
		return webman.NotFound("通知服务不可用")
	}
	id, ok := parseID(c.Param("id"))
	if !ok {
		return h.flash(c, "/admin/notifications", middleware.FlashError, "通知不存在")
	}
	if err := h.notifications.Delete(c.Request.Context(), user.ID, id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return h.flash(c, "/admin/notifications", middleware.FlashError, "通知不存在或已被删除")
		}
		return err
	}
	return h.flash(c, "/admin/notifications", middleware.FlashSuccess, "通知已删除")
}
