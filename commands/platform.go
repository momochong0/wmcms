package commands

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/bootstrap"
	"github.com/momochong0/wmcms/cache"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func init() {
	Register(&Command{
		Name:    "about",
		Usage:   "about",
		Summary: "显示应用、版本、运行环境与缓存/队列配置摘要",
		Run:     runAbout,
	})
	Register(&Command{
		Name:    "user:list",
		Usage:   "user:list",
		Summary: "列出全部后台用户（角色、状态与最后登录时间）",
		Run:     runUserList,
	})
	Register(&Command{
		Name:    "key:generate",
		Usage:   "key:generate [--show]",
		Summary: "生成新的 SESSION_SECRET 并写入 .env（--show 仅打印不写入）",
		Run:     runKeyGenerate,
	})
	Register(&Command{
		Name:    "session:cleanup",
		Usage:   "session:cleanup",
		Summary: "清理已过期/撤销的登录会话记录与过期的「记住我」令牌",
		Run:     runSessionCleanup,
	})
	Register(&Command{
		Name:    "cache:clear",
		Usage:   "cache:clear",
		Summary: "清空应用缓存（按 config/cache.yaml 配置的驱动）",
		Run:     runCacheClear,
	})
	Register(&Command{
		Name:    "cache:stats",
		Usage:   "cache:stats",
		Summary: "查看缓存驱动、前缀、默认 TTL 与条目数量",
		Run:     runCacheStats,
	})
	Register(&Command{
		Name:    "media:prune",
		Usage:   "media:prune [--dry-run]",
		Summary: "清理上传目录中未登记的孤立图片文件，并统计缺失文件的媒体记录",
		Run:     runMediaPrune,
	})
}

func runAbout(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("about")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()
	cfg := env.app.Config()
	outf("%s v%s", bootstrap.AppName, bootstrap.Version)
	outf("Go 版本: %s (%s/%s)", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	outf("应用根目录: %s", env.app.RootDir())
	outf("数据库: %s", cfg.String("database.path", "storage/database.sqlite"))
	outf("缓存驱动: %s（前缀 %s）", cfg.String("cache.driver", "file"), cfg.String("cache.prefix", "wmcms:"))
	outf("队列: %s（最大尝试 %d 次，退避基数 %ds）",
		cfg.String("queue.name", "default"),
		cfg.Int("queue.max_attempts", 3),
		cfg.Int("queue.retry_delay_seconds", 10))
	return 0
}

func runUserList(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("user:list")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()
	auth, err := webman.Resolve[*services.Auth]()
	if err != nil {
		errf("解析认证服务失败: %v", err)
		return 1
	}
	users, err := auth.ListUsers(ctx)
	if err != nil {
		errf("读取用户列表失败: %v", err)
		return 1
	}
	if len(users) == 0 {
		outf("暂无后台用户。运行 wmcms user:create 或 wmcms install 创建首个管理员。")
		return 0
	}
	tw := newTable(Output)
	fmt.Fprintln(tw, "ID	姓名	邮箱	角色	状态	最后登录")
	for _, u := range users {
		state := "已禁用"
		if u.Active {
			state = "启用"
		}
		fmt.Fprintf(tw, "%d	%s	%s	%s	%s	%s\n",
			u.ID, u.Name, u.Email, models.RoleLabel(u.Role), state, formatTime(u.LastLoginTime()))
	}
	flushTable(tw)
	outf("\n共 %d 个用户", len(users))
	return 0
}

func runKeyGenerate(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("key:generate")
	show := fs.Bool("show", false, "只打印新密钥，不写入 .env")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		errf("生成随机密钥失败: %v", err)
		return 1
	}
	secret := hex.EncodeToString(buf)
	if *show {
		outf("%s", secret)
		return 0
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		errf("解析应用根目录失败: %v", err)
		return 1
	}
	envPath := filepath.Join(absBase, ".env")
	data, err := os.ReadFile(envPath)
	if err != nil {
		if !os.IsNotExist(err) {
			errf("读取 .env 失败: %v", err)
			return 1
		}
		example, exErr := os.ReadFile(filepath.Join(absBase, ".env.example"))
		if exErr == nil {
			data = example
		}
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(content, "\n")
	replaced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		body := strings.TrimPrefix(trimmed, "export ")
		if strings.HasPrefix(body, "SESSION_SECRET=") {
			lines[i] = "SESSION_SECRET=" + secret
			replaced = true
			break
		}
	}
	if !replaced {
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		lines = append(lines, "SESSION_SECRET="+secret)
	}
	out := strings.Join(lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	if err := os.WriteFile(envPath, []byte(out), 0o600); err != nil {
		errf("写入 .env 失败: %v", err)
		return 1
	}
	outf("✓ 已生成新的 SESSION_SECRET 并写入 %s", envPath)
	outf("提示：更换会话密钥会使现有登录会话失效，请重启服务使其生效。")
	return 0
}

func runSessionCleanup(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("session:cleanup")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()
	sessions, err := webman.Resolve[*services.Sessions]()
	if err != nil {
		errf("解析会话服务失败: %v", err)
		return 1
	}
	remember, err := webman.Resolve[*services.Remember]()
	if err != nil {
		errf("解析记住我服务失败: %v", err)
		return 1
	}
	sn, err := sessions.Prune(ctx)
	if err != nil {
		errf("清理会话失败: %v", err)
		return 1
	}
	rn, err := remember.Prune(ctx)
	if err != nil {
		errf("清理记住我令牌失败: %v", err)
		return 1
	}
	outf("✓ 已清理过期会话 %d 条、过期记住我令牌 %d 条", sn, rn)
	return 0
}

func runCacheClear(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("cache:clear")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()
	mgr, err := webman.Resolve[*cache.Manager]()
	if err != nil {
		errf("解析缓存管理器失败: %v", err)
		return 1
	}
	if err := mgr.Flush(ctx); err != nil {
		errf("清空缓存失败: %v", err)
		return 1
	}
	outf("✓ 已清空缓存（驱动=%s，前缀=%s）", mgr.Driver(), mgr.Prefix())
	return 0
}

func runCacheStats(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("cache:stats")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()
	mgr, err := webman.Resolve[*cache.Manager]()
	if err != nil {
		errf("解析缓存管理器失败: %v", err)
		return 1
	}
	n, err := mgr.Count(ctx)
	if err != nil {
		errf("读取缓存统计失败: %v", err)
		return 1
	}
	outf("驱动: %s", mgr.Driver())
	outf("前缀: %s", mgr.Prefix())
	outf("默认 TTL: %s", mgr.DefaultTTL())
	outf("条目数: %d", n)
	return 0
}

func runMediaPrune(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("media:prune")
	dryRun := fs.Bool("dry-run", false, "只统计不删除")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()
	media, err := webman.Resolve[*services.Media]()
	if err != nil {
		errf("解析媒体服务失败: %v", err)
		return 1
	}
	res, err := media.Prune(ctx, *dryRun)
	if err != nil {
		errf("清理媒体文件失败: %v", err)
		return 1
	}
	if *dryRun {
		outf("演练模式：发现孤立文件 %d 个（未删除）；媒体记录缺失磁盘文件 %d 条", res.OrphanFiles, res.MissingFiles)
		return 0
	}
	outf("✓ 已清理孤立文件 %d 个；媒体记录缺失磁盘文件 %d 条", res.RemovedFiles, res.MissingFiles)
	return 0
}
