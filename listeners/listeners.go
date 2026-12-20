// Package listeners 把领域事件与日志、实时广播等副作用连接起来。
package listeners

import (
	"fmt"
	"time"

	"github.com/momochong0/webmango/go/event"
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/events"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/realtime"
)

func publish(hub *realtime.Hub, topic, eventType string, data any) {
	if hub == nil {
		return
	}
	hub.Publish(topic, eventType, data)
}

func articlePayload(a *models.Article) map[string]any {
	if a == nil {
		return nil
	}
	out := map[string]any{
		"id":     a.ID,
		"title":  a.Title,
		"slug":   a.Slug,
		"status": a.Status,
		"url":    "/article/" + a.Slug,
	}
	if a.Excerpt != "" {
		out["excerpt"] = a.Excerpt
	}
	if a.CoverImage != "" {
		out["cover_image"] = a.CoverImage
	}
	if a.CategoryName != "" {
		out["category"] = a.CategoryName
	}
	if a.PublishedAt != nil {
		out["published_at"] = a.PublishedAt.Format(time.RFC3339)
	}
	return out
}

// Register 在事件分发器上注册全部监听器（由 bootstrap.Setup 调用）。
// hub 非空时把领域事件广播到实时通道：admin 主题接收全部后台事件，
// public 主题仅接收已发布内容变更，user:<id> 主题接收个人站内通知。
func Register(d *event.Dispatcher, logger *webman.Logger, hub *realtime.Hub) {
	if d == nil {
		return
	}
	if logger == nil {
		logger = webman.Log()
	}

	d.On(events.ArticleCreated, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Infof("事件 %s: #%d %s (status=%s)", events.ArticleCreated, ev.Article.ID, ev.Article.Title, ev.Article.Status)
			publish(hub, realtime.TopicAdmin, events.ArticleCreated, articlePayload(ev.Article))
		}
	})
	d.On(events.ArticleUpdated, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Debugf("事件 %s: #%d %s", events.ArticleUpdated, ev.Article.ID, ev.Article.Title)
			publish(hub, realtime.TopicAdmin, events.ArticleUpdated, articlePayload(ev.Article))
		}
	})
	d.On(events.ArticlePublished, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Infof("事件 %s: #%d %s (slug=%s)", events.ArticlePublished, ev.Article.ID, ev.Article.Title, ev.Article.Slug)
			data := articlePayload(ev.Article)
			publish(hub, realtime.TopicPublic, events.ArticlePublished, data)
			publish(hub, realtime.TopicAdmin, events.ArticlePublished, data)
		}
	})
	d.On(events.ArticleDeleted, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Infof("事件 %s: #%d %s", events.ArticleDeleted, ev.Article.ID, ev.Article.Title)
			data := articlePayload(ev.Article)
			publish(hub, realtime.TopicAdmin, events.ArticleDeleted, data)
			if ev.Article.Status == models.StatusPublished {
				publish(hub, realtime.TopicPublic, events.ArticleDeleted, map[string]any{
					"id": ev.Article.ID, "slug": ev.Article.Slug,
				})
			}
		}
	})
	d.On(events.UserCreated, func(payload any) {
		if ev, ok := payload.(events.UserEvent); ok && ev.User != nil {
			logger.Infof("事件 %s: #%d %s (%s)", events.UserCreated, ev.User.ID, ev.User.Email, ev.User.Role)
			publish(hub, realtime.TopicAdmin, events.UserCreated, map[string]any{
				"id": ev.User.ID, "name": ev.User.Name, "email": ev.User.Email, "role": ev.User.Role,
			})
		}
	})
	d.On(events.UserLogin, func(payload any) {
		if ev, ok := payload.(events.UserEvent); ok && ev.User != nil {
			logger.Infof("事件 %s: #%d %s", events.UserLogin, ev.User.ID, ev.User.Email)
			publish(hub, realtime.TopicAdmin, events.UserLogin, map[string]any{
				"id": ev.User.ID, "name": ev.User.Name, "email": ev.User.Email,
			})
		}
	})
	d.On(events.SettingsUpdated, func(payload any) {
		if ev, ok := payload.(events.SettingsEvent); ok {
			logger.Infof("事件 %s: %v", events.SettingsUpdated, ev.Keys)
			publish(hub, realtime.TopicAdmin, events.SettingsUpdated, map[string]any{"keys": ev.Keys})
		}
	})
	d.On(events.NotificationCreated, func(payload any) {
		ev, ok := payload.(events.NotificationEvent)
		if !ok || ev.Notification == nil {
			return
		}
		n := ev.Notification
		data := map[string]any{
			"id":         n.ID,
			"user_id":    n.UserID,
			"type":       n.Type,
			"title":      n.Title,
			"body":       n.Body,
			"url":        n.URL,
			"read":       !n.Unread(),
			"created_at": n.CreatedAt.Format(time.RFC3339),
		}
		publish(hub, fmt.Sprintf("%s%d", realtime.TopicUserPrefix, n.UserID), events.NotificationCreated, data)
		publish(hub, realtime.TopicAdmin, events.NotificationCreated, data)
	})
}
