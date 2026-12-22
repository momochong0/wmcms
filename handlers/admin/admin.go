// Package admin 实现 wmcms 的内容管理后台：登录、仪表盘、文章、分类、页面、媒体库、设置与个人资料。
// 后台页面使用服务端渲染的 HTML 表单，所有写操作都要求会话登录与 CSRF 令牌。
package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/momochong0/webmango/go/event"
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

// perPage 是后台列表每页条数。
const perPage = 12

// Handler 聚合后台处理器所需的依赖。
type Handler struct {
	render     *render.Renderer
	auth       *services.Auth
	articles   *services.Articles
	categories *services.Categories
	tags       *services.Tags
	pages      *services.Pages
	settings   *services.Settings
	media      *services.Media
	products   *services.Products
	inquiries  *services.Inquiries
	queue      *services.Queue
	events     *event.Dispatcher
	logger     *webman.Logger
	version    string

	remember      *services.Remember
	sessions      *services.Sessions
	audit         *services.Audit
	notifications *services.Notifications
	authOpts      middleware.AuthOptions
}

// New 创建后台处理器。
func New(r *render.Renderer, auth *services.Auth, articles *services.Articles, categories *services.Categories, tags *services.Tags, pages *services.Pages, settings *services.Settings, media *services.Media, queue *services.Queue, events *event.Dispatcher, logger *webman.Logger, version string, remember *services.Remember, sessions *services.Sessions, audit *services.Audit, notifications *services.Notifications, authOpts middleware.AuthOptions, products *services.Products, inquiries *services.Inquiries) *Handler {
	return &Handler{
		render: r, products: products, inquiries: inquiries,
		auth:          auth,
		articles:      articles,
		categories:    categories,
		tags:          tags,
		pages:         pages,
		settings:      settings,
		media:         media,
		queue:         queue,
		events:        events,
		logger:        logger,
		version:       version,
		remember:      remember,
		sessions:      sessions,
		audit:         audit,
		notifications: notifications,
		authOpts:      authOpts,
	}
}

// option 是下拉选项（值 + 中文标签）。
type option struct {
	Value string
	Label string
}

func statusOptions() []option {
	out := make([]option, 0, len(models.ArticleStatuses))
	for _, s := range models.ArticleStatuses {
		out = append(out, option{Value: s, Label: models.StatusLabel(s)})
	}
	return out
}

func pageStatusOptions() []option {
	return []option{
		{Value: models.PageStatusDraft, Label: "草稿"},
		{Value: models.PageStatusPublished, Label: "已发布"},
	}
}

func (h *Handler) currentUser(c *webman.Context) *models.User {
	return middleware.CurrentUser(c)
}

// validationErrors 判断错误是否为字段级校验错误，并返回其内容。
func validationErrors(err error) (services.ValidationErrors, bool) {
	var verrs services.ValidationErrors
	if errors.As(err, &verrs) {
		return verrs, true
	}
	return nil, false
}

// fieldErrors 把校验错误转为模板读取的 map。
func fieldErrors(v services.ValidationErrors) map[string]string {
	out := make(map[string]string, len(v))
	for k, msg := range v {
		out[k] = msg
	}
	return out
}

func mergeErrors(a, b services.ValidationErrors) services.ValidationErrors {
	out := services.ValidationErrors{}
	for k, v := range a {
		out.Add(k, v)
	}
	for k, v := range b {
		out.Add(k, v)
	}
	return out
}

// flash 写入一次性提示并 303 重定向到 path（POST 后跳转，避免刷新重复提交）。
func (h *Handler) flash(c *webman.Context, path, kind, msg string) error {
	middleware.Flash(c, kind, msg)
	return c.Redirect(http.StatusSeeOther, path)
}

// itoa 把整数转为十进制字符串。
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// parseID 解析路由中的正整数 ID。
func parseID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// truncate 按字符数截断字符串。
func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// logInfo / logError 在 logger 非空时记录日志。
func (h *Handler) logInfo(format string, args ...any) {
	if h.logger != nil {
		h.logger.Infof(format, args...)
	}
}

func (h *Handler) logWarn(format string, args ...any) {
	if h.logger != nil {
		h.logger.Warnf(format, args...)
	}
}

// authCookieOptions 返回认证 Cookie 选项（由 bootstrap 从 session.yaml 读取）。
func (h *Handler) authCookieOptions() middleware.AuthOptions {
	opts := h.authOpts
	if h.remember != nil && opts.RememberCookie == "" {
		cc := h.remember.CookieConfig()
		opts.RememberCookie = cc.Name
		opts.CookiePath = cc.Path
		opts.Secure = cc.Secure
		opts.SameSite = cc.SameSite
	}
	def := middleware.DefaultAuthOptions()
	if opts.RememberCookie == "" {
		opts.RememberCookie = def.RememberCookie
	}
	if opts.CookiePath == "" {
		opts.CookiePath = def.CookiePath
	}
	if opts.SameSite == 0 {
		opts.SameSite = def.SameSite
	}
	return opts
}

// recordAudit 写入一条操作审计日志；失败只记警告，不影响主流程。
func (h *Handler) recordAudit(c *webman.Context, user *models.User, action, desc, subjectType string, subjectID *int64) {
	if h.audit == nil {
		return
	}
	if user == nil {
		user = h.currentUser(c)
	}
	entry := services.AuditEntry{
		Action:      action,
		Description: desc,
		SubjectType: subjectType,
		SubjectID:   subjectID,
		IP:          c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
	}
	if user != nil {
		id := user.ID
		entry.UserID = &id
		entry.UserName = user.Name
	}
	if _, err := h.audit.Record(c.Request.Context(), entry); err != nil {
		h.logWarn("写入审计日志失败（action=%s）: %v", action, err)
	}
}

// notify 给指定用户发送站内通知；失败只记警告，不影响主流程。
func (h *Handler) notify(c *webman.Context, userID int64, typ, title, body, url string) {
	if h.notifications == nil {
		return
	}
	if _, err := h.notifications.Notify(c.Request.Context(), userID, typ, title, body, url); err != nil {
		h.logWarn("发送站内通知失败（user=%d）: %v", userID, err)
	}
}

// notifyAdmins 给全部启用管理员发送站内通知（发布、设置变更等运营事件）。
func (h *Handler) notifyAdmins(c *webman.Context, typ, title, body, url string) {
	if h.notifications == nil {
		return
	}
	if _, err := h.notifications.NotifyAdmins(c.Request.Context(), typ, title, body, url); err != nil {
		h.logWarn("发送管理员通知失败: %v", err)
	}
}
