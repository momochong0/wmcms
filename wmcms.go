// Package wmcms 是应用的命令行入口分发层。
//
// 它只拦截 wmcms 自己的应用命令（install/migrate/user:*/queue:*/schedule:* 等）与 help，
// 其余命令（start/stop/restart/reload/status/route:list/version/make:*）以及内部 worker 模式
// 全部原样交给 webmango 的 CLI（webman.Main）处理，从而复用框架的进程管理能力。
package wmcms

import (
	"context"
	"os"
	"path/filepath"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/commands"
)

// delegateMain 是委托给 webmango CLI 的入口；webman.Main 内部会调用 os.Exit，
// 因此不会返回。测试可替换它来验证命令分发而不会让测试进程退出。
var delegateMain = func(opts webman.Options) int {
	webman.Main(opts)
	return 0
}

// Run 是 main 包的入口：使用操作系统参数执行 CLI 并以退出码结束进程。
func Run(opts webman.Options) {
	os.Exit(Dispatch(context.Background(), opts, os.Args[1:]))
}

// Dispatch 解析参数并执行命令，返回进程退出码。
//
// 规则：
//   - 处于 webmango 内部 worker 模式（WEBMANGO_ROLE 非空，或 args[0] == "__worker"）时，
//     不做任何解析，直接原样委托 webman.Main；
//   - help / --help / -h 输出 wmcms 自己的帮助（包含应用命令与框架命令摘要）；
//   - 命中已注册的应用命令时执行它（命令内部通过 webman.BuildApp 装配应用）；
//   - 其余情况（start/stop/status/route:list/version 等框架命令或未知命令）委托 webman.Main。
func Dispatch(ctx context.Context, opts webman.Options, args []string) int {
	if os.Getenv("WEBMANGO_ROLE") != "" || (len(args) > 0 && args[0] == "__worker") {
		return delegateMain(opts)
	}

	name := ""
	if len(args) > 0 {
		name = args[0]
	}

	switch name {
	case "help", "--help", "-h":
		commands.PrintHelp(os.Stdout, opts.Version)
		return 0
	case "":
		// 无参数：交给 webmango（默认执行 start）。
		return delegateMain(opts)
	}

	if cmd, ok := commands.Lookup(name); ok {
		base := opts.BasePath
		if base == "" {
			base = "."
		}
		if abs, err := filepath.Abs(base); err == nil {
			base = abs
		}
		return cmd.Run(ctx, base, args[1:])
	}

	return delegateMain(opts)
}
