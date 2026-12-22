// Package middleware 提供 wmcms 的 HTTP 中间件：安全响应头、CSRF 防护、登录认证与权限控制。
package middleware

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func init() {
	// 在包加载时注册全局中间件别名，使 config/middleware.yaml 的 global 列表可以直接引用。
	webman.RegisterMiddleware("security_headers", SecurityHeaders())
}

// SecurityHeaders 为所有响应添加基础安全响应头。
func SecurityHeaders() webman.Middleware {
	return func(next webman.Handler) webman.Handler {
		return func(c *webman.Context) error {
			c.WithHeader("X-Content-Type-Options", "nosniff")
			c.WithHeader("X-Frame-Options", "SAMEORIGIN")
			c.WithHeader("Referrer-Policy", "strict-origin-when-cross-origin")
			return next(c)
		}
	}
}

// ---------- CSRF ----------

const (
	sessionCSRFKey = "csrf_token"
	ctxCSRFKey     = "wmcms.csrf"
)

func generateToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand 失败属于极端情况，退回时间无关的固定长度占位会破坏安全性，
		// 因此这里直接 panic，由框架的 Recover 机制记录并返回 500。
		panic("wmcms: 无法生成随机 CSRF 令牌: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func ensureToken(c *webman.Context) string {
	s := c.Session()
	if tok := s.String(sessionCSRFKey); tok != "" {
		c.Set(ctxCSRFKey, tok)
		return tok
	}
	tok := generateToken()
	s.Set(sessionCSRFKey, tok)
	c.Set(ctxCSRFKey, tok)
	return tok
}

// CSRFToken 返回当前会话的 CSRF 令牌；不存在时生成并写入会话。
// 视图渲染器把它注入模板，通过隐藏字段 csrf_token 提交。
func CSRFToken(c *webman.Context) string {
	if v, ok := c.Get(ctxCSRFKey).(string); ok && v != "" {
		return v
	}
	return ensureToken(c)
}

// RotateCSRF 在登录等敏感操作后轮换 CSRF 令牌。
func RotateCSRF(c *webman.Context) string {
	tok := generateToken()
	c.Session().Set(sessionCSRFKey, tok)
	c.Set(ctxCSRFKey, tok)
	return tok
}

// CSRF 校验非安全请求（POST/PUT/PATCH/DELETE）中的 csrf_token 表单字段或 X-CSRF-Token 请求头。
// 安全方法会确保会话中存在令牌，供后续表单使用。
func CSRF() webman.Middleware {
	return func(next webman.Handler) webman.Handler {
		return func(c *webman.Context) error {
			token := ensureToken(c)
			switch c.Method() {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				return next(c)
			}
			submitted := c.Header("X-CSRF-Token")
			if submitted == "" {
				submitted = c.Post("csrf_token")
			}
			if submitted == "" || !hmac.Equal([]byte(submitted), []byte(token)) {
				return webman.Forbidden("CSRF 校验失败，请刷新页面后重试")
			}
			return next(c)
		}
	}
}

// ---------- 登录认证与权限 ----------

const (
	sessionUserKey  = "auth_user_id"
	sessionTrackKey = "auth_session_id"
	ctxUserKey      = "auth.user"
	ctxSessionKey   = "auth.session"
	ctxAutoLoginKey = "auth.auto_login"
)

// AuthOptions 是「记住我」Cookie 的相关配置。
type AuthOptions struct {
	RememberCookie string
	Secure         bool
	SameSite       http.SameSite
	CookiePath     string
}

// DefaultAuthOptions 返回默认的认证 Cookie 选项。
func DefaultAuthOptions() AuthOptions {
	return AuthOptions{
		RememberCookie: "wmcms_remember",
		SameSite:       http.SameSiteLaxMode,
		CookiePath:     "/",
	}
}

// AuthDeps 是认证中间件所需的依赖集合；Remember/Sessions/Audit 可为 nil（仅影响对应增强能力）。
type AuthDeps struct {
	Auth     *services.Auth
	Remember *services.Remember
	Sessions *services.Sessions
	Audit    *services.Audit
	Options  AuthOptions
}

func (d AuthDeps) normalized() AuthDeps {
	def := DefaultAuthOptions()
	if d.Remember != nil {
		cc := d.Remember.CookieConfig()
		if d.Options.RememberCookie == "" {
			d.Options.RememberCookie = cc.Name
		}
		if d.Options.CookiePath == "" {
			d.Options.CookiePath = cc.Path
		}
		d.Options.Secure = d.Options.Secure || cc.Secure
		if d.Options.SameSite == 0 {
			d.Options.SameSite = cc.SameSite
		}
	}
	if d.Options.RememberCookie == "" {
		d.Options.RememberCookie = def.RememberCookie
	}
	if d.Options.CookiePath == "" {
		d.Options.CookiePath = def.CookiePath
	}
	if d.Options.SameSite == 0 {
		d.Options.SameSite = def.SameSite
	}
	return d
}

// sessionUserID 兼容文件 Session 反序列化后的 float64 与内存中的 int/int64。
func sessionUserID(s *webman.Session) int64 {
	if s == nil {
		return 0
	}
	switch v := s.Get(sessionUserKey).(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	default:
		return 0
	}
}

// CurrentUser 返回当前请求已登录的用户（未登录时为 nil）。
func CurrentUser(c *webman.Context) *models.User {
	u, _ := c.Get(ctxUserKey).(*models.User)
	return u
}

// CurrentSession 返回当前请求对应的会话跟踪记录（未启用跟踪或未登录时为 nil）。
func CurrentSession(c *webman.Context) *models.AdminSession {
	s, _ := c.Get(ctxSessionKey).(*models.AdminSession)
	return s
}

// WasAutoLogin 判断当前请求是否由「记住我」自动登录。
func WasAutoLogin(c *webman.Context) bool {
	v, _ := c.Get(ctxAutoLoginKey).(bool)
	return v
}

// SessionTrackingID 返回当前会话在 admin_sessions 表中的跟踪 ID。
func SessionTrackingID(c *webman.Context) string {
	s := c.Session()
	if s == nil {
		return ""
	}
	return s.String(sessionTrackKey)
}

// BindSession 把会话跟踪 ID 写入 webman Session（下次请求持久化到服务端会话存储）。
func BindSession(c *webman.Context, id string) {
	if s := c.Session(); s != nil && id != "" {
		s.Set(sessionTrackKey, id)
	}
}

func loadSessionUser(c *webman.Context, auth *services.Auth) *models.User {
	if u := CurrentUser(c); u != nil {
		return u
	}
	if auth == nil {
		return nil
	}
	id := sessionUserID(c.Session())
	if id <= 0 {
		return nil
	}
	u, err := auth.UserByID(c.Request.Context(), id)
	if err != nil || !u.Active {
		c.Session().Delete(sessionUserKey).Delete(sessionTrackKey)
		return nil
	}
	c.Set(ctxUserKey, u)
	return u
}

// SessionUser 从当前会话加载已登录用户（不校验会话跟踪记录，供登录/登出等非受保护处理器使用）。
func SessionUser(c *webman.Context, auth *services.Auth) *models.User {
	return loadSessionUser(c, auth)
}

// StartSession 把用户写入会话：先清空登录前的旧会话数据，再保存用户 ID 并轮换 CSRF 令牌。
func StartSession(c *webman.Context, userID int64) {
	s := c.Session()
	s.Destroy()
	s.Set(sessionUserKey, userID)
	RotateCSRF(c)
}

// DestroySession 销毁当前会话（退出登录）。
func DestroySession(c *webman.Context) {
	c.Session().Destroy()
}

// SetRememberCookie 写入「记住我」Cookie；raw 为 "selector:validator" 原始令牌。
func SetRememberCookie(c *webman.Context, opts AuthOptions, raw string, maxAge int) {
	if raw == "" {
		return
	}
	if maxAge <= 0 {
		maxAge = 30 * 24 * 3600
	}
	c.SetCookie(&http.Cookie{
		Name:     opts.RememberCookie,
		Value:    raw,
		Path:     opts.CookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   opts.Secure,
		SameSite: opts.SameSite,
	})
}

// ClearRememberCookie 让浏览器立即过期「记住我」Cookie。
func ClearRememberCookie(c *webman.Context, opts AuthOptions) {
	c.SetCookie(&http.Cookie{
		Name:     opts.RememberCookie,
		Value:    "",
		Path:     opts.CookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   opts.Secure,
		SameSite: opts.SameSite,
	})
}

// RememberCookieValue 读取本次请求携带的「记住我」原始 Cookie 值。
func RememberCookieValue(c *webman.Context, opts AuthOptions) string {
	return c.Cookie(opts.RememberCookie)
}

func (d AuthDeps) unauthorized(c *webman.Context) error {
	if c.WantsJSON() {
		return webman.Unauthorized("请先登录")
	}
	next := url.QueryEscape(c.URI())
	return c.Redirect(http.StatusFound, "/admin/login?next="+next)
}

func (d AuthDeps) clearRemember(c *webman.Context) {
	if raw := c.Cookie(d.Options.RememberCookie); raw != "" {
		if d.Remember != nil {
			_ = d.Remember.Revoke(c.Request.Context(), raw)
		}
	}
	ClearRememberCookie(c, d.Options)
}

func (d AuthDeps) auditAutoLogin(c *webman.Context, u *models.User) {
	if d.Audit == nil || u == nil {
		return
	}
	id := u.ID
	_, _ = d.Audit.Record(c.Request.Context(), services.AuditEntry{
		UserID:      &id,
		UserName:    u.Name,
		Action:      "auth.remember_login",
		Description: "通过「记住我」自动登录",
		SubjectType: "user",
		SubjectID:   &id,
		IP:          c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
	})
}

// autoLogin 在 Safe 方法上尝试用「记住我」Cookie 自动登录并轮换令牌。
func (d AuthDeps) autoLogin(c *webman.Context) *models.User {
	if d.Remember == nil || d.Auth == nil {
		return nil
	}
	ctx := c.Request.Context()
	raw := c.Cookie(d.Options.RememberCookie)
	if raw == "" {
		return nil
	}
	userID, newRaw, err := d.Remember.Consume(ctx, raw)
	if err != nil {
		ClearRememberCookie(c, d.Options)
		return nil
	}
	u, err := d.Auth.UserByID(ctx, userID)
	if err != nil || !u.Active {
		_, _ = d.Remember.RevokeByUser(ctx, userID)
		ClearRememberCookie(c, d.Options)
		return nil
	}

	StartSession(c, u.ID)
	selector, _, _ := services.ParseRememberCookie(newRaw)
	if d.Sessions != nil {
		rec, err := d.Sessions.Start(ctx, u.ID, c.ClientIP(), c.Request.UserAgent(), true, selector)
		if err != nil {
			_ = d.Remember.Revoke(ctx, newRaw)
			ClearRememberCookie(c, d.Options)
			c.Session().Destroy()
			return nil
		}
		BindSession(c, rec.ID)
		c.Set(ctxSessionKey, rec)
	}
	SetRememberCookie(c, d.Options, newRaw, int(d.Remember.TTL()/1e9))
	c.Set(ctxUserKey, u)
	c.Set(ctxAutoLoginKey, true)
	d.auditAutoLogin(c, u)
	return u
}

// RequireAuth 要求请求已登录：校验会话跟踪状态（未撤销、未空闲超时），
// 未登录的页面请求在安全方法上会尝试「记住我」Cookie 自动登录；否则 JSON 请求返回 401，
// 页面请求重定向到后台登录页。
func (d AuthDeps) RequireAuth(next webman.Handler) webman.Handler {
	d = d.normalized()
	return func(c *webman.Context) error {
		ctx := c.Request.Context()
		u := CurrentUser(c)
		if u == nil {
			u = loadSessionUser(c, d.Auth)
		}
		if u != nil {
			if d.Sessions != nil {
				rec, err := d.Sessions.Touch(ctx, SessionTrackingID(c))
				if err != nil {
					if errors.Is(err, services.ErrNotFound) {
						// 会话已被强制下线或空闲超时：清理本地会话与关联的记住我令牌。
						d.clearRemember(c)
						c.Session().Destroy()
						return d.unauthorized(c)
					}
					return err
				}
				c.Set(ctxSessionKey, rec)
			}
			return next(c)
		}
		switch c.Method() {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			if u = d.autoLogin(c); u != nil {
				return next(c)
			}
		}
		return d.unauthorized(c)
	}
}

// OptionalAuth 在会话已登录时加载当前用户，供公开实时连接（/ws）识别用户频道身份。
// 不强制登录、不触发「记住我」自动登录；会话追踪已撤销或空闲超时则按未登录处理。
func (d AuthDeps) OptionalAuth(next webman.Handler) webman.Handler {
	d = d.normalized()
	return func(c *webman.Context) error {
		if d.Auth == nil || sessionUserID(c.Session()) <= 0 {
			return next(c)
		}
		if d.Sessions != nil {
			if _, err := d.Sessions.Touch(c.Request.Context(), SessionTrackingID(c)); err != nil {
				if errors.Is(err, services.ErrNotFound) {
					c.Session().Destroy()
					return next(c)
				}
				return err
			}
		}
		loadSessionUser(c, d.Auth)
		return next(c)
	}
}

// RequireRoles 在认证之后限制角色，数据范围另由业务服务校验。
func RequireRoles(roles ...string) webman.Middleware {
	return func(next webman.Handler) webman.Handler {
		return func(c *webman.Context) error {
			u := CurrentUser(c)
			if u == nil {
				return webman.Unauthorized("请先登录")
			}
			for _, role := range roles {
				if u.Role == role {
					return next(c)
				}
			}
			return webman.Forbidden("当前角色无权访问")
		}
	}
}

// RequireAdmin 要求当前用户为管理员（需放在 RequireAuth 之后使用）。
func RequireAdmin() webman.Middleware {
	return func(next webman.Handler) webman.Handler {
		return func(c *webman.Context) error {
			u := CurrentUser(c)
			if u == nil {
				return webman.Unauthorized("请先登录")
			}
			if !u.IsAdmin() {
				return webman.Forbidden("需要管理员权限")
			}
			return next(c)
		}
	}
}

// ---------- 一次性提示（Flash） ----------

const (
	flashTypeKey    = "flash_type"
	flashMessageKey = "flash_message"

	// FlashSuccess 成功提示。
	FlashSuccess = "success"
	// FlashError 错误提示。
	FlashError = "error"
	// FlashInfo 普通信息提示。
	FlashInfo = "info"
)

// FlashMessage 是一次性提示消息。
type FlashMessage struct {
	Type    string
	Message string
}

// Flash 把提示消息写入会话，在下一个页面渲染时展示一次。
func Flash(c *webman.Context, kind, message string) {
	if kind == "" {
		kind = FlashInfo
	}
	c.Session().Set(flashTypeKey, kind).Set(flashMessageKey, message)
}

// PopFlash 读取并清除待展示的提示消息；没有时返回 nil。
func PopFlash(c *webman.Context) *FlashMessage {
	s := c.Session()
	msg := s.String(flashMessageKey)
	if strings.TrimSpace(msg) == "" {
		return nil
	}
	kind := s.String(flashTypeKey)
	if kind == "" {
		kind = FlashInfo
	}
	s.Delete(flashTypeKey).Delete(flashMessageKey)
	return &FlashMessage{Type: kind, Message: msg}
}
