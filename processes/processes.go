// Package processes 注册 wmcms 的 webmango 自定义进程：队列消费者与定时任务调度器。
// 在 main.go 中通过匿名导入触发 init 注册，master 根据 config/process.yaml 拉起对应进程。
package processes

import (
	"context"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/schedule"
	"github.com/momochong0/wmcms/services"
)

// 进程处理器名称（与 config/process.yaml 中的 handler 对应）。
const (
	QueueHandler    = "queue"
	ScheduleHandler = "schedule"
)

func init() {
	webman.RegisterProcess(QueueHandler, func() webman.Process { return &queueProcess{} })
	webman.RegisterProcess(ScheduleHandler, func() webman.Process { return &scheduleProcess{} })
}

// queueProcess 持续从队列领取任务并执行。
type queueProcess struct{}

// Start 阻塞运行直到 ctx 被取消（收到优雅停止/重载信号）。
func (p *queueProcess) Start(ctx context.Context, w *webman.WorkerHandle) error {
	q, err := webman.Resolve[*services.Queue]()
	if err != nil {
		return err
	}
	queueName := w.Config.String("queue.name", q.QueueName())
	sleep := time.Duration(w.Config.Int("queue.sleep_ms", 500)) * time.Millisecond
	if sleep <= 0 {
		sleep = 500 * time.Millisecond
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		res, err := q.WorkOnceIn(ctx, queueName)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			w.Logger.Errorf("队列进程领取任务失败: %v", err)
			if !sleepCtx(ctx, 2*time.Second) {
				return nil
			}
			continue
		}
		if res.Processed {
			if res.Err != nil {
				w.Logger.Warnf("队列任务 %s (id=%d) 执行失败: %v", res.Job, res.JobID, res.Err)
			} else {
				w.Logger.Infof("队列任务 %s (id=%d) 执行成功", res.Job, res.JobID)
			}
			continue
		}
		if !sleepCtx(ctx, sleep) {
			return nil
		}
	}
}

// scheduleProcess 周期性执行 schedule.Kernel 中的定时任务。
type scheduleProcess struct{}

// Start 阻塞运行直到 ctx 被取消。
func (p *scheduleProcess) Start(ctx context.Context, w *webman.WorkerHandle) error {
	kernel, err := webman.Resolve[*schedule.Kernel]()
	if err != nil {
		return err
	}
	interval := time.Duration(w.Config.Int("cms.schedule_interval_seconds", 60)) * time.Second
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	run := func() {
		for _, res := range kernel.RunOnce(ctx, time.Now()) {
			if res.Err != nil {
				w.Logger.Errorf("定时任务 %s 执行失败: %v", res.Name, res.Err)
				continue
			}
			w.Logger.Infof("定时任务 %s: %s", res.Name, res.Summary)
		}
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			run()
		}
	}
}

// sleepCtx 等待 d 或 ctx 取消；返回 false 表示 ctx 已取消。
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
