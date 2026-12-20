// Package commands 注册 wmcms 的应用级 CLI 命令（迁移、安装、用户、队列、定时任务）。
// 命令通过 init() 自注册，由根包 wmcms 在 Dispatch 中查找并执行；
// 未命中的命令仍原样交给 webmango 的 CLI（start/stop/status/route:list 等）。
package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"text/tabwriter"
)

// Command 描述一个应用命令。
type Command struct {
	// Name 是命令行中的命令名，例如 "migrate:status"。
	Name string
	// Usage 是用法示例，例如 "install [--demo] [--email EMAIL]"。
	Usage string
	// Summary 是一句话说明。
	Summary string
	// Run 执行命令并返回进程退出码；base 为应用根目录（绝对路径）。
	Run func(ctx context.Context, base string, args []string) int
}

// Output 与 ErrorOutput 允许测试重定向命令输出；默认分别写入 os.Stdout 与 os.Stderr。
var (
	Output      io.Writer = os.Stdout
	ErrorOutput io.Writer = os.Stderr
)

var registry = map[string]*Command{}

// Register 注册命令（同名覆盖）。供各命令文件的 init 调用。
func Register(cmd *Command) {
	if cmd == nil || cmd.Name == "" || cmd.Run == nil {
		panic("commands: 命令名称与 Run 不能为空")
	}
	registry[cmd.Name] = cmd
}

// Lookup 按名称查找命令。
func Lookup(name string) (*Command, bool) {
	cmd, ok := registry[name]
	return cmd, ok
}

// All 返回按名称排序的全部已注册命令。
func All() []*Command {
	out := make([]*Command, 0, len(registry))
	for _, cmd := range registry {
		out = append(out, cmd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// PrintHelp 输出 wmcms 的帮助信息（应用命令 + 框架命令摘要）。
func PrintHelp(w io.Writer, version string) {
	if version == "" {
		version = "dev"
	}
	fmt.Fprintf(w, "wmcms v%s - 基于 webmango 的 Go 内容管理系统\n\n", version)
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  wmcms <command> [options]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "应用命令:")
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, cmd := range All() {
		fmt.Fprintf(tw, "  %s\t%s\n", cmd.Usage, cmd.Summary)
	}
	_ = tw.Flush()
	fmt.Fprintln(w)
	fmt.Fprintln(w, "框架命令（由 webmango 提供）:")
	fmt.Fprintln(w, "  start [-d] [--workers N] [--listen ADDR]   启动 HTTP 服务与队列/调度进程（默认前台）")
	fmt.Fprintln(w, "  stop | restart | reload | status           停止、重启、平滑重载或查看运行状态")
	fmt.Fprintln(w, "  route:list                                 列出全部已注册路由")
	fmt.Fprintln(w, "  version                                    显示版本")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "首次使用:")
	fmt.Fprintln(w, "  wmcms install --demo   执行迁移、创建管理员并写入示例内容")
	fmt.Fprintln(w, "  wmcms start            前台启动服务（默认 http://0.0.0.0:8787）")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "环境变量:")
	fmt.Fprintln(w, "  APP_ENV APP_DEBUG APP_URL SESSION_SECRET DATABASE_PATH RUNTIME_PATH LOG_DIR")
	fmt.Fprintln(w, "  SESSION_PATH UPLOADS_DIR ADMIN_EMAIL ADMIN_PASSWORD ADMIN_NAME WMCMS_BASE_PATH")
	fmt.Fprintln(w, "  CACHE_DRIVER CACHE_PATH CACHE_PREFIX CACHE_TTL")
	fmt.Fprintln(w, "  SESSION_REMEMBER_DAYS SESSION_REMEMBER_COOKIE")
	fmt.Fprintln(w, "  FRONTEND_SOURCE_DIR FRONTEND_OUTPUT_DIR FRONTEND_MANIFEST FRONTEND_BASE_URL")
	fmt.Fprintln(w, "  FRONTEND_FALLBACK_URL FRONTEND_DEV_SERVER FRONTEND_VERSION FRONTEND_INERTIA FRONTEND_INERTIA_ROOT")
	fmt.Fprintln(w, "  WEBMANGO_LISTEN WEBMANGO_WORKERS 覆盖监听地址与 HTTP worker 数量")
}

// outf 向 Output 写一行。
func outf(format string, args ...any) {
	fmt.Fprintf(Output, format+"\n", args...)
}

// errf 向 ErrorOutput 写一行。
func errf(format string, args ...any) {
	fmt.Fprintf(ErrorOutput, format+"\n", args...)
}
