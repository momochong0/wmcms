// Package listeners 把领域事件与日志等副作用连接起来。
package listeners

import (
	"github.com/momochong0/webmango/go/event"
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/events"
)

// Register 在事件分发器上注册全部监听器（由 bootstrap.Setup 调用）。
func Register(d *event.Dispatcher, logger *webman.Logger) {
	if d == nil {
		return
	}
	if logger == nil {
		logger = webman.Log()
	}

	d.On(events.ArticleCreated, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Infof("事件 %s: #%d %s (status=%s)", events.ArticleCreated, ev.Article.ID, ev.Article.Title, ev.Article.Status)
		}
	})
	d.On(events.ArticleUpdated, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Debugf("事件 %s: #%d %s", events.ArticleUpdated, ev.Article.ID, ev.Article.Title)
		}
	})
	d.On(events.ArticlePublished, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Infof("事件 %s: #%d %s (slug=%s)", events.ArticlePublished, ev.Article.ID, ev.Article.Title, ev.Article.Slug)
		}
	})
	d.On(events.ArticleDeleted, func(payload any) {
		if ev, ok := payload.(events.ArticleEvent); ok && ev.Article != nil {
			logger.Infof("事件 %s: #%d %s", events.ArticleDeleted, ev.Article.ID, ev.Article.Title)
		}
	})
	d.On(events.UserCreated, func(payload any) {
		if ev, ok := payload.(events.UserEvent); ok && ev.User != nil {
			logger.Infof("事件 %s: #%d %s (%s)", events.UserCreated, ev.User.ID, ev.User.Email, ev.User.Role)
		}
	})
	d.On(events.UserLogin, func(payload any) {
		if ev, ok := payload.(events.UserEvent); ok && ev.User != nil {
			logger.Infof("事件 %s: #%d %s", events.UserLogin, ev.User.ID, ev.User.Email)
		}
	})
	d.On(events.SettingsUpdated, func(payload any) {
		if ev, ok := payload.(events.SettingsEvent); ok {
			logger.Infof("事件 %s: %v", events.SettingsUpdated, ev.Keys)
		}
	})
}
