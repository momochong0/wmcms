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
)

// UserRoles 是全部合法用户角色。
var UserRoles = []string{RoleAdmin, RoleEditor}

// ValidRole 判断角色是否合法。
func ValidRole(s string) bool {
	return s == RoleAdmin || s == RoleEditor
}

// RoleLabel 返回角色的中文显示名。
func RoleLabel(s string) string {
	switch s {
	case RoleAdmin:
		return "管理员"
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
