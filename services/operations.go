package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Health struct{ Failed, Mail, Delayed, Overdue int }

func (s *Inquiries) Health(ctx context.Context) (Health, error) {
	var h Health
	e := s.db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE failed_at IS NOT NULL),count(*) FILTER(WHERE failed_at IS NOT NULL AND job='inquiry.notify'),count(*) FILTER(WHERE failed_at IS NULL AND available_at<unixepoch()-900),(SELECT count(*) FROM inquiries WHERE due_at<unixepoch() AND status NOT IN ('lost','won','spam')) FROM jobs`).Scan(&h.Failed, &h.Mail, &h.Delayed, &h.Overdue)
	return h, e
}
func (s *Inquiries) Alert(ctx context.Context, n *Notifications, topic, title, body string, now time.Time) error {
	day := now.Format("2006-01-02")
	r, e := s.db.ExecContext(ctx, "INSERT INTO operation_alerts(topic,day) VALUES(?,?) ON CONFLICT(topic) DO UPDATE SET day=excluded.day WHERE day<>excluded.day", topic, day)
	if e != nil {
		return e
	}
	if count, _ := r.RowsAffected(); count == 0 {
		return nil
	}
	_, e = n.NotifyAdmins(ctx, "warning", title, body, "/admin/health")
	if e != nil {
		_, _ = s.db.ExecContext(ctx, "DELETE FROM operation_alerts WHERE topic=? AND day=?", topic, day)
	}
	return e
}
func (s *Inquiries) Monitor(ctx context.Context, n *Notifications, now time.Time) (string, error) {
	h, e := s.Health(ctx)
	if e != nil {
		return "", e
	}
	summary := fmt.Sprintf("失败任务 %d，含通知邮件 %d，延迟超过 15 分钟 %d", h.Failed, h.Mail, h.Delayed)
	if h.Failed+h.Delayed > 0 {
		e = s.Alert(ctx, n, "jobs", "队列异常", summary, now)
	}
	return summary, e
}
func (s *Backups) DailySite(ctx context.Context, base, uploads, dir, mirror string, now time.Time) (string, error) {
	name := "wmcms-site-" + now.Format("2006-01-02")
	if dir == "" {
		dir = s.dir
	}
	source := filepath.Join(dir, name)
	for index, root := range []string{dir, mirror} {
		if root == "" {
			continue
		}
		dst := filepath.Join(root, name)
		if mark, e := os.ReadFile(filepath.Join(dst, "COMPLETE")); e == nil && string(mark) == "wmcms-v1" {
			continue
		}
		if e := os.MkdirAll(root, 0700); e != nil {
			return "", e
		}
		if _, e := os.Stat(dst); e == nil {
			return "", errors.New("站点目录已存在但快照不完整，请检查")
		}
		var err error
		if index == 0 {
			err = s.Site(ctx, base, uploads, dst)
		} else {
			err = RestoreSite(ctx, source, dst)
		}
		if err != nil {
			return "", err
		}
	}
	return "站点快照已完成 " + name, nil
}
