package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/services"
)

func init() {
	Register(&Command{
		Name:    "queue:stats",
		Usage:   "queue:stats",
		Summary: "查看队列等待、执行中、失败与总任务数",
		Run:     runQueueStats,
	})
	Register(&Command{
		Name:    "queue:failed",
		Usage:   "queue:failed [--page N] [--per-page N]",
		Summary: "分页查看失败任务列表",
		Run:     runQueueFailed,
	})
	Register(&Command{
		Name:    "queue:retry",
		Usage:   "queue:retry --id ID | --all",
		Summary: "重新入队单条或全部失败任务（清零尝试次数）",
		Run:     runQueueRetry,
	})
	Register(&Command{
		Name:    "queue:forget",
		Usage:   "queue:forget --id ID",
		Summary: "删除指定失败任务记录",
		Run:     runQueueForget,
	})
	Register(&Command{
		Name:    "queue:flush",
		Usage:   "queue:flush --force",
		Summary: "清空全部失败任务记录（需 --force 确认）",
		Run:     runQueueFlush,
	})
}

func resolveQueueEnv(ctx context.Context, base string) (*appEnv, *services.Queue, int) {
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return nil, nil, 1
	}
	q, err := webman.Resolve[*services.Queue]()
	if err != nil {
		env.close()
		errf("解析队列服务失败: %v", err)
		return nil, nil, 1
	}
	return env, q, 0
}

func runQueueStats(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("queue:stats")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, q, code := resolveQueueEnv(ctx, base)
	if env == nil {
		return code
	}
	defer env.close()
	st, err := q.Stats(ctx)
	if err != nil {
		errf("读取队列统计失败: %v", err)
		return 1
	}
	tw := newTable(Output)
	fmt.Fprintln(tw, "QUEUE	PENDING	RESERVED	FAILED	TOTAL")
	fmt.Fprintf(tw, "%s	%d	%d	%d	%d\n", q.QueueName(), st.Pending, st.Reserved, st.Failed, st.Total)
	flushTable(tw)
	return 0
}

func runQueueFailed(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("queue:failed")
	page := fs.Int("page", 1, "页码（从 1 开始）")
	perPage := fs.Int("per-page", 15, "每页条数")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, q, code := resolveQueueEnv(ctx, base)
	if env == nil {
		return code
	}
	defer env.close()
	res, err := q.Failed(ctx, *page, *perPage)
	if err != nil {
		errf("读取失败任务失败: %v", err)
		return 1
	}
	if len(res.Items) == 0 {
		outf("没有失败任务。")
		return 0
	}
	tw := newTable(Output)
	fmt.Fprintln(tw, "ID	JOB	QUEUE	ATTEMPTS	FAILED_AT	ERROR")
	for _, j := range res.Items {
		failedAt := "—"
		if j.FailedAt != nil {
			failedAt = formatTime(*j.FailedAt)
		}
		fmt.Fprintf(tw, "%d	%s	%s	%d/%d	%s	%s\n",
			j.ID, j.Name, j.Queue, j.Attempts, j.MaxAttempts, failedAt, j.LastError)
	}
	flushTable(tw)
	outf("\n第 %d 页，每页 %d 条，共 %d 条失败任务", res.Page, res.PerPage, res.Total)
	return 0
}

func runQueueRetry(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("queue:retry")
	id := fs.Int64("id", 0, "要重试的失败任务 ID")
	all := fs.Bool("all", false, "重试全部失败任务")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if !*all && *id <= 0 {
		errf("用法: wmcms queue:retry --id ID 或 wmcms queue:retry --all")
		return 2
	}
	env, q, code := resolveQueueEnv(ctx, base)
	if env == nil {
		return code
	}
	defer env.close()
	if *all {
		n, err := q.RetryAllFailed(ctx)
		if err != nil {
			errf("重试失败任务失败: %v", err)
			return 1
		}
		outf("✓ 已重新入队 %d 条失败任务", n)
		return 0
	}
	if err := q.RetryFailed(ctx, *id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			errf("失败任务 #%d 不存在", *id)
		} else {
			errf("重试失败任务失败: %v", err)
		}
		return 1
	}
	outf("✓ 已重新入队任务 #%d", *id)
	return 0
}

func runQueueForget(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("queue:forget")
	id := fs.Int64("id", 0, "要删除的失败任务 ID")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if *id <= 0 {
		errf("用法: wmcms queue:forget --id ID")
		return 2
	}
	env, q, code := resolveQueueEnv(ctx, base)
	if env == nil {
		return code
	}
	defer env.close()
	if err := q.DeleteFailed(ctx, *id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			errf("失败任务 #%d 不存在", *id)
		} else {
			errf("删除失败任务失败: %v", err)
		}
		return 1
	}
	outf("✓ 已删除失败任务 #%d", *id)
	return 0
}

func runQueueFlush(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("queue:flush")
	force := fs.Bool("force", false, "确认清空全部失败任务")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if !*force {
		errf("危险操作：请添加 --force 确认清空全部失败任务")
		return 2
	}
	env, q, code := resolveQueueEnv(ctx, base)
	if env == nil {
		return code
	}
	defer env.close()
	n, err := q.FlushFailed(ctx)
	if err != nil {
		errf("清空失败任务失败: %v", err)
		return 1
	}
	outf("✓ 已清空 %d 条失败任务", n)
	return 0
}
