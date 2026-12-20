package commands

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/schedule"
	"github.com/momochong0/wmcms/services"
)

func init() {
	Register(&Command{
		Name:    "queue:work",
		Usage:   "queue:work [--once] [--queue NAME] [--sleep DURATION]",
		Summary: "消费队列任务（常驻直到 Ctrl+C；--once 最多处理一条后退出）",
		Run:     runQueueWork,
	})
	Register(&Command{
		Name:    "schedule:run",
		Usage:   "schedule:run",
		Summary: "立即执行一轮全部定时任务",
		Run:     runScheduleRun,
	})
	Register(&Command{
		Name:    "schedule:list",
		Usage:   "schedule:list",
		Summary: "列出全部已注册的定时任务",
		Run:     runScheduleList,
	})
}

func runQueueWork(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("queue:work")
	once := fs.Bool("once", false, "最多处理一条任务后退出（无论是否领到任务）")
	queueName := fs.String("queue", "", "要消费的队列名（默认取 queue.name 配置）")
	sleep := fs.Duration("sleep", 0, "队列为空时的轮询间隔（默认取 queue.sleep_ms 配置）")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	q, err := webman.Resolve[*services.Queue]()
	if err != nil {
		errf("解析队列服务失败: %v", err)
		return 1
	}
	qname := *queueName
	if qname == "" {
		qname = env.app.Config().String("queue.name", q.QueueName())
	}
	wait := *sleep
	if wait <= 0 {
		wait = time.Duration(env.app.Config().Int("queue.sleep_ms", 500)) * time.Millisecond
	}
	if wait <= 0 {
		wait = 500 * time.Millisecond
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *once {
		res, err := q.WorkOnceIn(ctx, qname)
		if err != nil {
			errf("领取任务失败: %v", err)
			return 1
		}
		if !res.Processed {
			outf("队列 %s 暂无到期任务。", qname)
			return 0
		}
		reportQueueResult(res)
		return 0
	}

	outf("队列进程已启动：queue=%s sleep=%s（Ctrl+C 退出）", qname, wait)
	for {
		if ctx.Err() != nil {
			outf("队列进程已停止。")
			return 0
		}
		res, err := q.WorkOnceIn(ctx, qname)
		if err != nil {
			if ctx.Err() != nil {
				outf("队列进程已停止。")
				return 0
			}
			errf("领取任务失败: %v", err)
			if !sleepCtx(ctx, 2*time.Second) {
				outf("队列进程已停止。")
				return 0
			}
			continue
		}
		if res.Processed {
			reportQueueResult(res)
			continue
		}
		if !sleepCtx(ctx, wait) {
			outf("队列进程已停止。")
			return 0
		}
	}
}

func reportQueueResult(res services.WorkResult) {
	switch {
	case res.Err == nil:
		outf("✓ 已处理 %s (id=%d)", res.Job, res.JobID)
	case res.Failed:
		errf("✗ %s (id=%d) 已达最大重试次数并标记失败: %v", res.Job, res.JobID, res.Err)
	default:
		errf("! %s (id=%d) 执行失败，稍后重试: %v", res.Job, res.JobID, res.Err)
	}
}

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

func runScheduleRun(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("schedule:run")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	kernel, err := webman.Resolve[*schedule.Kernel]()
	if err != nil {
		errf("解析定时任务内核失败: %v", err)
		return 1
	}
	results := kernel.RunOnce(ctx, time.Now())
	failed := 0
	for _, res := range results {
		if res.Err != nil {
			failed++
			errf("✗ %s: %v", res.Name, res.Err)
			continue
		}
		outf("✓ %s: %s", res.Name, res.Summary)
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func runScheduleList(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("schedule:list")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	kernel, err := webman.Resolve[*schedule.Kernel]()
	if err != nil {
		errf("解析定时任务内核失败: %v", err)
		return 1
	}
	tasks := kernel.Tasks()
	tw := newTable(Output)
	fmt.Fprintln(tw, "NAME\tEXPRESSION\tDESCRIPTION")
	for _, task := range tasks {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", task.Name, task.Expression, task.Description)
	}
	flushTable(tw)
	outf("\n共 %d 个定时任务（由 schedule 进程每 %d 秒执行一次）", len(tasks), env.app.Config().Int("cms.schedule_interval_seconds", 60))
	return 0
}

func newTable(w interface{ Write([]byte) (int, error) }) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
}

func flushTable(tw *tabwriter.Writer) {
	_ = tw.Flush()
}
