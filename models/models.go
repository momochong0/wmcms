// Package models 定义 wmcms 的领域模型、状态常量与小工具函数。
package models

import "time"

// 文章状态。
const (
	StatusDraft     = "draft"
	StatusScheduled = "scheduled"
	StatusPublished = "published"
	StatusArchived  = "archived"
)

// ArticleStatuses 是文章全部合法状态（按工作流顺序排列）。
var ArticleStatuses = []string{StatusDraft, StatusScheduled, StatusPublished, StatusArchived}

// ValidArticleStatus 判断文章状态是否合法。
func ValidArticleStatus(s string) bool {
	for _, v := range ArticleStatuses {
		if v == s {
			return true
		}
	}
	return false
}

// 页面状态。
const (
	PageStatusDraft     = "draft"
	PageStatusPublished = "published"
)

// PageStatuses 是页面全部合法状态。
var PageStatuses = []string{PageStatusDraft, PageStatusPublished}

// ValidPageStatus 判断页面状态是否合法。
func ValidPageStatus(s string) bool {
	return s == PageStatusDraft || s == PageStatusPublished
}

// StatusLabel 返回状态的中文显示名。
func StatusLabel(s string) string {
	switch s {
	case StatusDraft:
		return "草稿"
	case StatusScheduled:
		return "定时发布"
	case StatusPublished:
		return "已发布"
	case StatusArchived:
		return "已归档"
	default:
		return s
	}
}

// 用户角色。
const (
	RoleAdmin  = "admin"
	RoleEditor = "editor"
	RoleSales  = "sales"
)

// UserRoles 是全部合法用户角色。
var UserRoles = []string{RoleAdmin, RoleEditor, RoleSales}

// ValidRole 判断角色是否合法。
func ValidRole(s string) bool {
	return s == RoleAdmin || s == RoleEditor || s == RoleSales
}

// RoleLabel 返回角色的中文显示名。
func RoleLabel(s string) string {
	switch s {
	case RoleAdmin:
		return "管理员"
	case RoleSales:
		return "业务员"
	case RoleEditor:
		return "编辑"
	default:
		return s
	}
}

// User 是后台用户。密码哈希不会进入 JSON 输出。
type User struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	Active      bool       `json:"active"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// IsAdmin 判断用户是否为管理员。
func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

func (u User) IsSales() bool    { return u.Role == RoleSales }
func (u User) RoleText() string { return RoleLabel(u.Role) }

// LastLoginTime 返回最后登录时间（未登录过时为零值）。
func (u User) LastLoginTime() time.Time {
	if u.LastLoginAt == nil {
		return time.Time{}
	}
	return *u.LastLoginAt
}

// Category 是文章分类。
type Category struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	Description  string    `json:"description"`
	SortOrder    int       `json:"sort_order"`
	ArticleCount int       `json:"article_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Tag 是文章标签。
type Tag struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	ArticleCount int       `json:"article_count,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Article 是文章实体。
type Article struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	Slug         string     `json:"slug"`
	Excerpt      string     `json:"excerpt"`
	Body         string     `json:"body"`
	CoverImage   string     `json:"cover_image"`
	Status       string     `json:"status"`
	CategoryID   *int64     `json:"category_id,omitempty"`
	CategoryName string     `json:"category_name,omitempty"`
	CategorySlug string     `json:"category_slug,omitempty"`
	AuthorID     *int64     `json:"author_id,omitempty"`
	AuthorName   string     `json:"author_name,omitempty"`
	Views        int64      `json:"views"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	DeletedAt    *time.Time `json:"deleted_at,omitempty"`
	Tags         []Tag      `json:"tags"`
}

// PublishedTime 返回发布时间（未设置时为零值），便于模板配合 date 函数使用。
func (a Article) PublishedTime() time.Time {
	if a.PublishedAt == nil {
		return time.Time{}
	}
	return *a.PublishedAt
}

// StatusText 返回状态中文名。
func (a Article) StatusText() string { return StatusLabel(a.Status) }

// DeletedTime 返回删除时间（未删除时为零值），便于模板配合 date 函数使用。
func (a Article) DeletedTime() time.Time {
	if a.DeletedAt == nil {
		return time.Time{}
	}
	return *a.DeletedAt
}

// Page 是独立页面（如“关于本站”）。
type Page struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Slug      string    `json:"slug"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	ShowInNav bool      `json:"show_in_nav"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// StatusText 返回页面状态中文名。
func (p Page) StatusText() string {
	if p.Status == PageStatusPublished {
		return "已发布"
	}
	return "草稿"
}

// Setting 是站点配置项。
type Setting struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Media 是已上传的图片资源。
type Media struct {
	ID           int64     `json:"id"`
	Filename     string    `json:"filename"`
	OriginalName string    `json:"original_name"`
	Mime         string    `json:"mime"`
	Size         int64     `json:"size"`
	UploadedBy   *int64    `json:"uploaded_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// URL 返回媒体文件的访问地址。
func (m Media) URL() string { return "/media/" + m.Filename }

// SizeKB 返回便于展示的大小（KB，保留一位小数）。
func (m Media) SizeKB() string {
	return formatKB(m.Size)
}

// ---------- 平台模型（供 ORM 仓库与 SQL 共用，db 标签映射列名） ----------

// AdminSession 是后台登录会话的跟踪记录（设备管理、强制下线）。
type AdminSession struct {
	ID               string     `db:"id" orm:"pk" json:"id"`
	UserID           int64      `db:"user_id" json:"user_id"`
	IP               string     `db:"ip" json:"ip"`
	UserAgent        string     `db:"user_agent" json:"user_agent"`
	Remember         bool       `db:"remember" json:"remember"`
	RememberSelector string     `db:"remember_selector" json:"-"`
	LastActivityAt   time.Time  `db:"last_activity_at" json:"last_activity_at"`
	CreatedAt        time.Time  `db:"created_at" json:"created_at"`
	RevokedAt        *time.Time `db:"revoked_at" json:"revoked_at,omitempty"`
}

// TableName 返回表名。
func (AdminSession) TableName() string { return "admin_sessions" }

// Active 判断会话是否未撤销。
func (s AdminSession) Active() bool { return s.RevokedAt == nil }

// RememberToken 是「记住我」持久登录令牌（selector + 哈希后的 validator）。
type RememberToken struct {
	ID         int64      `db:"id" json:"id"`
	UserID     int64      `db:"user_id" json:"user_id"`
	Selector   string     `db:"selector" json:"selector"`
	TokenHash  string     `db:"token_hash" json:"-"`
	IP         string     `db:"ip" json:"ip"`
	UserAgent  string     `db:"user_agent" json:"user_agent"`
	LastUsedAt *time.Time `db:"last_used_at" json:"last_used_at,omitempty"`
	ExpiresAt  time.Time  `db:"expires_at" json:"expires_at"`
	CreatedAt  time.Time  `db:"created_at" json:"created_at"`
}

// TableName 返回表名。
func (RememberToken) TableName() string { return "remember_tokens" }

// AuditLog 是后台操作审计记录。
type AuditLog struct {
	ID          int64     `db:"id" json:"id"`
	UserID      *int64    `db:"user_id" json:"user_id,omitempty"`
	UserName    string    `db:"user_name" json:"user_name"`
	Action      string    `db:"action" json:"action"`
	Description string    `db:"description" json:"description"`
	SubjectType string    `db:"subject_type" json:"subject_type,omitempty"`
	SubjectID   *int64    `db:"subject_id" json:"subject_id,omitempty"`
	IP          string    `db:"ip" json:"ip,omitempty"`
	UserAgent   string    `db:"user_agent" json:"user_agent,omitempty"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
}

// TableName 返回表名。
func (AuditLog) TableName() string { return "audit_logs" }

// ActionLabel 返回审计动作的中文名称。
func (a AuditLog) ActionLabel() string { return AuditActionLabel(a.Action) }

// AuditActionLabel 返回常见审计动作的中文名称。
func AuditActionLabel(action string) string {
	switch action {
	case "auth.login":
		return "登录成功"
	case "auth.login_failed":
		return "登录失败"
	case "auth.logout":
		return "退出登录"
	case "auth.remember_login":
		return "记住我登录"
	case "password.change":
		return "修改密码"
	case "session.revoke":
		return "强制下线"
	case "article.create":
		return "创建文章"
	case "article.update":
		return "更新文章"
	case "article.delete":
		return "删除文章"
	case "article.restore":
		return "恢复文章"
	case "article.force_delete":
		return "彻底删除文章"
	case "category.create", "category.update", "category.delete":
		return "管理分类"
	case "page.create", "page.update", "page.delete":
		return "管理页面"
	case "media.upload":
		return "上传媒体"
	case "media.delete":
		return "删除媒体"
	case "settings.update":
		return "更新站点设置"
	default:
		return action
	}
}

// Notification 是站内通知。
type Notification struct {
	ID        int64      `db:"id" json:"id"`
	UserID    int64      `db:"user_id" json:"user_id"`
	Type      string     `db:"type" json:"type"`
	Title     string     `db:"title" json:"title"`
	Body      string     `db:"body" json:"body"`
	URL       string     `db:"url" json:"url"`
	ReadAt    *time.Time `db:"read_at" json:"read_at,omitempty"`
	CreatedAt time.Time  `db:"created_at" json:"created_at"`
}

// TableName 返回表名。
func (Notification) TableName() string { return "notifications" }

// Unread 判断通知是否未读。
func (n Notification) Unread() bool { return n.ReadAt == nil }

// TypeLabel 返回通知类型的中文名称。
func (n Notification) TypeLabel() string {
	switch n.Type {
	case "success":
		return "成功"
	case "warning":
		return "提醒"
	case "error":
		return "错误"
	default:
		return "信息"
	}
}
