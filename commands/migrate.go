package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
)

func init() {
	Register(&Command{
		Name:    "migrate",
		Usage:   "migrate",
		Summary: "执行全部未应用的数据库迁移",
		Run:     runMigrate,
	})
	Register(&Command{
		Name:    "migrate:status",
		Usage:   "migrate:status",
		Summary: "查看数据库迁移状态",
		Run:     runMigrateStatus,
	})
	Register(&Command{
		Name:    "migrate:rollback",
		Usage:   "migrate:rollback [--steps N]",
		Summary: "回滚最近 N 个批次的迁移（默认 1）",
		Run:     runMigrateRollback,
	})
}

// newFlagSet 创建带统一错误处理的 FlagSet。
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(ErrorOutput)
	return fs
}

// parseFlags 解析参数；返回 false 表示调用方应直接返回 exitCode。
func parseFlags(fs *flag.FlagSet, args []string) (bool, int) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, 0
		}
		errf("参数错误: %v", err)
		return false, 2
	}
	if fs.NArg() > 0 {
		errf("多余的参数: %s", strings.Join(fs.Args(), " "))
		return false, 2
	}
	return true, 0
}

func runMigrate(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("migrate")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	applied, err := migrateAll(ctx, env.db)
	if err != nil {
		errf("迁移失败: %v", err)
		return 1
	}
	if len(applied) == 0 {
		outf("没有待执行的迁移，数据库已是最新状态。")
		return 0
	}
	outf("已执行 %d 个迁移:", len(applied))
	for _, m := range applied {
		outf("  [%s] %s", m.Version, m.Name)
	}
	return 0
}

func runMigrateStatus(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("migrate:status")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	statuses, err := database.Statuses(ctx, env.db, migrations.All())
	if err != nil {
		errf("读取迁移状态失败: %v", err)
		return 1
	}
	tw := newTable(Output)
	fmt.Fprintln(tw, "VERSION\tNAME\tSTATUS\tBATCH\tAPPLIED_AT")
	pending := 0
	for _, st := range statuses {
		status := "Ran"
		batch := "-"
		appliedAt := "—"
		if st.Applied {
			batch = fmt.Sprintf("%d", st.Batch)
			appliedAt = formatTime(st.AppliedAt)
		} else {
			status = "Pending"
			pending++
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", st.Version, st.Name, status, batch, appliedAt)
	}
	flushTable(tw)
	if pending == 0 {
		outf("\n共 %d 个迁移，全部已应用。", len(statuses))
	} else {
		outf("\n共 %d 个迁移，%d 个待执行（运行 wmcms migrate）。", len(statuses), pending)
	}
	return 0
}

func runMigrateRollback(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("migrate:rollback")
	steps := fs.Int("steps", 1, "回滚最近多少个批次的迁移")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if *steps < 1 {
		errf("--steps 必须大于等于 1")
		return 2
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	rolled, err := database.Rollback(ctx, env.db, migrations.All(), *steps)
	if err != nil {
		errf("回滚失败: %v", err)
		return 1
	}
	if len(rolled) == 0 {
		outf("没有可回滚的迁移。")
		return 0
	}
	outf("已回滚 %d 个迁移:", len(rolled))
	for _, m := range rolled {
		outf("  [%s] %s", m.Version, m.Name)
	}
	return 0
}
