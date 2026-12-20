package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/events"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

// safeNext 校验登录后的跳转地址，只允许站内以单个 "/" 开头的相对路径，防止开放重定向。
func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return ""
	}
	if strings.ContainsAny(next, "\r\n\\") {
		return ""
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return ""
	}
	if strings.HasPrefix(u.Path, "/admin/login") {
		return ""
	}
	return next
}

// ShowLogin 渲染登录页。
func (h *Handler) ShowLogin(c *webman.Context) error {
	return h.render.Standalone(c, http.StatusOK, "login", render.Data{
		"PageTitle": "登录",
		"Email":     "",
		"Next":      safeNext(c.Query("next")),
	})
}

// Login 校验邮箱与密码，成功后写入会话并跳转到后台首页（或 next 指定的站内地址）。
func (h *Handler) Login(c *webman.Context) error {
	ctx := c.Request.Context()
	email := strings.TrimSpace(c.Post("email"))
	password := c.Post("password")
	next := safeNext(c.Post("next"))

	user, err := h.auth.Login(ctx, email, password)
	if err != nil {
		if errors.Is(err, services.ErrInvalidCredentials) || errors.Is(err, services.ErrUserDisabled) {
			h.logWarn("后台登录失败: email=%s ip=%s reason=%v", email, c.ClientIP(), err)
			return h.render.Standalone(c, http.StatusUnauthorized, "login", render.Data{
				"PageTitle": "登录",
				"Email":     email,
				"Next":      next,
				"Error":     err.Error(),
			})
		}
		return err
	}

	// 清空旧会话数据、写入用户 ID 并轮换 CSRF 令牌。
	middleware.StartSession(c, user.ID)
	middleware.Flash(c, middleware.FlashSuccess, "欢迎回来，"+user.Name)
	if h.events != nil {
		h.events.Emit(events.UserLogin, events.UserEvent{User: user, At: time.Now()})
	}
	h.logInfo("后台登录成功: #%d %s (%s) ip=%s", user.ID, user.Email, user.Role, c.ClientIP())

	if next == "" {
		next = "/admin"
	}
	return c.Redirect(http.StatusSeeOther, next)
}

// Logout 销毁会话并回到登录页。
func (h *Handler) Logout(c *webman.Context) error {
	if u := h.currentUser(c); u != nil {
		h.logInfo("后台退出登录: #%d %s", u.ID, u.Email)
	}
	middleware.DestroySession(c)
	return c.Redirect(http.StatusSeeOther, "/admin/login")
}
