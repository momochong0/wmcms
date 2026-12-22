package admin

import (
	"net/http"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

// Dashboard 渲染后台仪表盘：内容统计、队列状态、最近文章与待发布文章。
func (h *Handler) Dashboard(c *webman.Context) error {
	if h.currentUser(c).IsSales() {
		return c.Redirect(http.StatusFound, "/admin/inquiries")
	}
	ctx := c.Request.Context()

	counts, err := h.articles.CountByStatus(ctx)
	if err != nil {
		return err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	catN, err := h.categories.Count(ctx)
	if err != nil {
		return err
	}
	pageN, err := h.pages.Count(ctx)
	if err != nil {
		return err
	}
	tagN, err := h.tags.Count(ctx)
	if err != nil {
		return err
	}
	mediaN, err := h.media.Count(ctx)
	if err != nil {
		return err
	}
	userN, err := h.auth.CountUsers(ctx)
	if err != nil {
		return err
	}
	views, err := h.articles.TotalViews(ctx)
	if err != nil {
		return err
	}
	qstats, err := h.queue.Stats(ctx)
	if err != nil {
		return err
	}
	jobs, err := h.queue.Recent(ctx, 6)
	if err != nil {
		return err
	}
	recent, err := h.articles.List(ctx, services.ArticleFilter{Page: 1, PerPage: 6})
	if err != nil {
		return err
	}
	scheduled, err := h.articles.List(ctx, services.ArticleFilter{Status: models.StatusScheduled, Page: 1, PerPage: 5, Sort: "oldest"})
	if err != nil {
		return err
	}
	// 最近审计日志（仅管理员可见）与当前用户未读通知（页面下方运营动态区）。
	user := h.currentUser(c)
	recentAudit := make([]models.AuditLog, 0, 6)
	if h.audit != nil && user != nil && user.IsAdmin() {
		recentAudit, err = h.audit.Recent(ctx, 6)
		if err != nil {
			return err
		}
	}
	recentNotifs := make([]models.Notification, 0)
	if user != nil && h.notifications != nil {
		recentNotifs, err = h.notifications.ListForUser(ctx, user.ID, false, 4)
		if err != nil {
			return err
		}
	}

	// 把队列任务时间转为本地时间文本，避免模板直接格式化 time.Time 指针。
	type jobRow struct {
		ID        int64
		Queue     string
		Name      string
		Attempts  int
		Max       int
		State     string
		LastError string
		CreatedAt time.Time
	}
	rows := make([]jobRow, 0, len(jobs))
	for _, j := range jobs {
		state := "等待中"
		switch {
		case j.FailedAt != nil:
			state = "已失败"
		case j.ReservedAt != nil:
			state = "执行中"
		}
		rows = append(rows, jobRow{
			ID: j.ID, Queue: j.Queue, Name: j.Name, Attempts: j.Attempts, Max: j.MaxAttempts,
			State: state, LastError: j.LastError, CreatedAt: j.CreatedAt,
		})
	}

	return h.render.Admin(c, http.StatusOK, "dashboard", render.Data{
		"PageTitle":      "仪表盘",
		"ActiveNav":      "dashboard",
		"Counts":         counts,
		"TotalArticles":  total,
		"CategoryCount":  catN,
		"PageCount":      pageN,
		"TagCount":       tagN,
		"MediaCount":     mediaN,
		"UserCount":      userN,
		"TotalViews":     views,
		"QueueStats":     qstats,
		"Jobs":           rows,
		"RecentArticles": recent.Items,
		"Scheduled":      scheduled.Items,
		"ScheduledCount": counts[models.StatusScheduled],
		"PublishedCount": counts[models.StatusPublished],
		"DraftCount":     counts[models.StatusDraft],
		"ArchivedCount":  counts[models.StatusArchived],
		"RecentAudit":    recentAudit,
		"RecentNotifs":   recentNotifs,
		"RealtimeWS":     "/admin/ws?topic=admin",
		"IsAdmin":        user != nil && user.IsAdmin(),
		"Version":        h.version,
	})
}
