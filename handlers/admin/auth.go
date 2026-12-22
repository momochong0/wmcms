package admin

import (
	"errors"
	"github.com/momochong0/wmcms/plugins"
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
	remember := c.Post("remember")

	user, err := h.auth.Login(ctx, email, password)
	if err != nil {
		if errors.Is(err, services.ErrInvalidCredentials) || errors.Is(err, services.ErrUserDisabled) {
			h.logWarn("后台登录失败: email=%s ip=%s reason=%v", email, c.ClientIP(), err)
			h.recordAudit(c, nil, "auth.login_failed", "登录失败："+truncate(email, 80), "user", nil)
			return h.render.Standalone(c, http.StatusUnauthorized, "login", render.Data{
				"PageTitle": "登录",
				"Email":     email,
				"Next":      next,
				"Error":     err.Error(),
			})
		}
		return err
	}

	if plugins.Enabled("factor") {
		remember = ""
		ok, e := webman.MustResolve[*plugins.SecondFactor]().Check(ctx, user.ID, c.Post("otp"), time.Now())
		if e != nil {
			return e
		}
		if !ok {
			h.recordAudit(c, user, "auth.factor_failed", "动态验证码未通过", "user", &user.ID)
			return h.render.Standalone(c, 401, "login", render.Data{"PageTitle": "登录", "Error": "请检查动态验证码和设备时间", "Email": email, "Next": next})
		}
	}
	// 清理本次客户端之前可能残留的旧会话跟踪与「记住我」令牌，避免同一浏览器重复登录后留下活跃记录。
	oldTrack := middleware.SessionTrackingID(c)
	oldRemember := middleware.RememberCookieValue(c, h.authCookieOptions())
	if h.sessions != nil && oldTrack != "" {
		h.sessions.RevokeIfActive(ctx, oldTrack)
	}
	if h.remember != nil && oldRemember != "" {
		_ = h.remember.Revoke(ctx, oldRemember)
	}
	middleware.ClearRememberCookie(c, h.authCookieOptions())

	// 记住我：签发持久令牌（Cookie 保存 selector:validator，服务端只存哈希）。
	var rememberRaw string
	var rememberSelector string
	if remember != "" && h.remember != nil {
		rememberRaw, err = h.remember.Issue(ctx, user.ID, c.ClientIP(), c.Request.UserAgent())
		if err != nil {
			return err
		}
		rememberSelector, _, _ = services.ParseRememberCookie(rememberRaw)
	}

	// 清空旧会话数据、写入用户 ID 并轮换 CSRF 令牌。
	middleware.StartSession(c, user.ID)
	c.Session().Set("second_factor", "")
	if plugins.Enabled("factor") {
		c.Session().Set("second_factor", "verified")
	}
	if h.sessions != nil {
		rec, err := h.sessions.Start(ctx, user.ID, c.ClientIP(), c.Request.UserAgent(), rememberRaw != "", rememberSelector)
		if err != nil {
			if rememberRaw != "" && h.remember != nil {
				_ = h.remember.Revoke(ctx, rememberRaw)
			}
			return err
		}
		middleware.BindSession(c, rec.ID)
	}
	if rememberRaw != "" {
		middleware.SetRememberCookie(c, h.authCookieOptions(), rememberRaw, int(h.remember.TTL()/time.Second))
	}
	middleware.Flash(c, middleware.FlashSuccess, "欢迎回来，"+user.Name)
	if h.events != nil {
		h.events.Emit(events.UserLogin, events.UserEvent{User: user, At: time.Now()})
	}
	id := user.ID
	h.recordAudit(c, user, "auth.login", "登录后台（"+user.Email+"）", "user", &id)
	h.logInfo("后台登录成功: #%d %s (%s) ip=%s", user.ID, user.Email, user.Role, c.ClientIP())

	if next == "" {
		next = "/admin"
	}
	return c.Redirect(http.StatusSeeOther, next)
}

// Logout 销毁会话、撤销记住我令牌并回到登录页。
func (h *Handler) Logout(c *webman.Context) error {
	ctx := c.Request.Context()
	u := h.currentUser(c)
	if u == nil {
		u = middleware.SessionUser(c, h.auth)
	}
	if u != nil {
		h.logInfo("后台退出登录: #%d %s", u.ID, u.Email)
	}
	if h.sessions != nil {
		h.sessions.RevokeIfActive(ctx, middleware.SessionTrackingID(c))
	}
	if h.remember != nil {
		if raw := middleware.RememberCookieValue(c, h.authCookieOptions()); raw != "" {
			_ = h.remember.Revoke(ctx, raw)
		}
	}
	middleware.ClearRememberCookie(c, h.authCookieOptions())
	if u != nil {
		id := u.ID
		h.recordAudit(c, u, "auth.logout", "退出登录", "user", &id)
	}
	middleware.DestroySession(c)
	return c.Redirect(http.StatusSeeOther, "/admin/login")
}
