// Package schedule 定义 wmcms 的定时任务内核。
// 调度进程（processes 包）或 `wmcms schedule:run` 会周期性执行全部任务。
package schedule

import (
	"context"
	"fmt"
	"time"

	"github.com/momochong0/wmcms/jobs"
	"github.com/momochong0/wmcms/services"
)

// Task 是一项定时任务。
type Task struct {
	Name        string
	Expression  string
	Description string
	// Run 执行任务并返回一句话摘要。
	Run func(ctx context.Context, now time.Time) (string, error)
}

// Result 是一次任务执行的结果。
type Result struct {
	Name    string
	Summary string
	Err     error
}

// Kernel 持有全部定时任务定义。
type Kernel struct {
	tasks []Task
}

// New 创建定时任务内核：
//   - publish-scheduled：找出到期的定时文章，并把发布动作派发到队列；
//   - prune-failed-jobs：清理超过 pruneAfter 的失败任务记录。
func New(articles *services.Articles, queue *services.Queue, pruneAfter time.Duration) *Kernel {
	if pruneAfter <= 0 {
		pruneAfter = 7 * 24 * time.Hour
	}
	tasks := []Task{
		{
			Name:        "publish-scheduled",
			Expression:  "every minute",
			Description: "扫描到期的定时文章并派发 article.publish 队列任务",
			Run: func(ctx context.Context, now time.Time) (string, error) {
				ids, err := articles.DueScheduledIDs(ctx, now)
				if err != nil {
					return "", err
				}
				dispatched := 0
				for _, id := range ids {
					if _, err := queue.Dispatch(ctx, jobs.PublishArticle, jobs.PublishArticlePayload{ArticleID: id}); err != nil {
						return fmt.Sprintf("到期文章 %d 篇，已派发 %d 篇，派发失败: %v", len(ids), dispatched, err), err
					}
					dispatched++
				}
				if len(ids) == 0 {
					return "没有到期的定时文章", nil
				}
				return fmt.Sprintf("发现 %d 篇到期文章，已派发 %d 个发布任务", len(ids), dispatched), nil
			},
		},
		{
			Name:        "prune-failed-jobs",
			Expression:  "every minute",
			Description: fmt.Sprintf("清理 %d 天前的失败队列任务", int(pruneAfter.Hours()/24)),
			Run: func(ctx context.Context, _ time.Time) (string, error) {
				n, err := queue.PruneFailed(ctx, pruneAfter)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("清理了 %d 条失败任务", n), nil
			},
		},
	}
	return &Kernel{tasks: tasks}
}

func (k *Kernel) Trade(inquiries *services.Inquiries, notifications *services.Notifications, ttl time.Duration, backup *services.Backups, daily bool) {
	k.tasks = append(k.tasks, Task{Name: "trade-maintenance", Expression: "every minute", Description: "清理过期询价篮和恢复中断邮件任务", Run: func(ctx context.Context, now time.Time) (string, error) { return inquiries.Maintain(ctx, now, ttl) }}, Task{Name: "follow-reminders", Expression: "every minute", Description: "发送询盘到期提醒", Run: func(ctx context.Context, now time.Time) (string, error) {
		n, err := inquiries.Remind(ctx, now, notifications)
		return fmt.Sprintf("已提醒 %d 条", n), err
	}})
	if daily {
		k.tasks = append(k.tasks, Task{Name: "daily-backup", Expression: "daily", Description: "每日 SQLite 快照", Run: backup.Daily})
	}
}

// Tasks 返回全部任务定义（副本）。
func (k *Kernel) Tasks() []Task {
	return append([]Task(nil), k.tasks...)
}

// RunOnce 依次执行全部任务并返回每项结果。
func (k *Kernel) RunOnce(ctx context.Context, now time.Time) []Result {
	results := make([]Result, 0, len(k.tasks))
	for _, task := range k.tasks {
		summary, err := task.Run(ctx, now)
		results = append(results, Result{Name: task.Name, Summary: summary, Err: err})
	}
	return results
}

func (k *Kernel) Operations(inquiries *services.Inquiries, n *services.Notifications, backup *services.Backups, monitor, daily bool, base, uploads, dir, mirror string) {
	if monitor {
		k.tasks = append(k.tasks, Task{Name: "health-monitor", Expression: "every minute", Description: "异常队列与邮件告警", Run: func(ctx context.Context, now time.Time) (string, error) { return inquiries.Monitor(ctx, n, now) }})
	}
	if daily {
		k.tasks = append(k.tasks, Task{Name: "site-snapshot", Expression: "daily", Description: "每日站点快照和异地目录副本", Run: func(ctx context.Context, now time.Time) (string, error) {
			msg, e := backup.DailySite(ctx, base, uploads, dir, mirror, now)
			if e != nil {
				_ = inquiries.Alert(ctx, n, "snapshot", "站点快照异常", "请检查备份目录及调度日志", now)
			}
			return msg, e
		}})
	}
}
