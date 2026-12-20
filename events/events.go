// Package events 定义 wmcms 的领域事件名称与载荷类型。
// 事件通过 webmango 的 event.Dispatcher 同步分发，监听器在 listeners 包中注册。
package events

import (
	"time"

	"github.com/momochong0/wmcms/models"
)

// 事件名称常量。
const (
	ArticleCreated      = "article.created"
	ArticleUpdated      = "article.updated"
	ArticlePublished    = "article.published"
	ArticleDeleted      = "article.deleted"
	UserCreated         = "user.created"
	UserLogin           = "user.login"
	SettingsUpdated     = "settings.updated"
	NotificationCreated = "notification.created"
)

// ArticleEvent 是文章相关事件的载荷。
type ArticleEvent struct {
	Article *models.Article
	At      time.Time
}

// UserEvent 是用户相关事件的载荷。
type UserEvent struct {
	User *models.User
	At   time.Time
}

// SettingsEvent 是站点设置更新事件的载荷。
type SettingsEvent struct {
	Keys []string
	At   time.Time
}

// NotificationEvent 是站内通知创建事件的载荷。
type NotificationEvent struct {
	Notification *models.Notification
	At           time.Time
}

// AuditEvent 是需要在实时通道广播的审计事件（预留）。
type AuditEvent struct {
	Action string
	At     time.Time
}
