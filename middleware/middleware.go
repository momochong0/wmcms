// Package middleware 提供 wmcms 的 HTTP 中间件：安全响应头、CSRF 防护、登录认证与权限控制。
package middleware

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
	sessionUserKey = "auth_user_id"
	ctxUserKey     = "auth.user"
)

// sessionUserID 兼容文件 Session 反序列化后的 float64 与内存中的 int/int64。
func sessionUserID(s *webman.Session) int64 {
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
		c.Session().Delete(sessionUserKey)
		return nil
	}
	c.Set(ctxUserKey, u)
	return u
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

// RequireAuth 要求请求已登录：未登录时 JSON 请求返回 401，页面请求重定向到后台登录页。
func RequireAuth(auth *services.Auth) webman.Middleware {
	return func(next webman.Handler) webman.Handler {
		return func(c *webman.Context) error {
			if loadSessionUser(c, auth) == nil {
				if c.WantsJSON() {
					return webman.Unauthorized("请先登录")
				}
				next := url.QueryEscape(c.URI())
				return c.Redirect(http.StatusFound, "/admin/login?next="+next)
			}
			return next(c)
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
