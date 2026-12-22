package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/services"
)

// DispatchRun 按名称查找已注册命令并以 base/args 执行。
func DispatchRun(ctx context.Context, base, name string, args ...string) int {
	cmd, ok := Lookup(name)
	if !ok || cmd == nil {
		panic("未注册的命令: " + name)
	}
	return cmd.Run(ctx, base, args)
}

// isolateCmdEnv 把命令依赖的数据库、运行时、日志、会话与上传目录全部隔离到临时目录，
// 并重定向 Output/ErrorOutput，返回仓库根目录作为 base。
func isolateCmdEnv(t *testing.T) (base string, out, errOut *bytes.Buffer) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join(".."))
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "config", "app.yaml")); err != nil {
		t.Fatalf("未找到仓库根目录: %s", root)
	}
	tmp := t.TempDir()
	t.Setenv("APP_DEBUG", "false")
	t.Setenv("BACKUP_DAILY", "false")
	t.Setenv("BACKUP_DIR", filepath.Join(tmp, "backups"))
	t.Setenv("DATABASE_PATH", filepath.Join(tmp, "database.sqlite"))
	t.Setenv("RUNTIME_PATH", filepath.Join(tmp, "runtime"))
	t.Setenv("LOG_DIR", filepath.Join(tmp, "runtime", "logs"))
	t.Setenv("SESSION_PATH", filepath.Join(tmp, "runtime", "session"))
	t.Setenv("UPLOADS_DIR", filepath.Join(tmp, "uploads"))
	t.Setenv("SESSION_SECRET", "wmcms-commands-test-secret")
	t.Setenv("ADMIN_EMAIL", "")
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("ADMIN_NAME", "")
	t.Setenv("WMCMS_BASE_PATH", "")
	t.Setenv("WEBMANGO_ROLE", "")

	out = &bytes.Buffer{}
	errOut = &bytes.Buffer{}
	oldOut, oldErr := Output, ErrorOutput
	Output, ErrorOutput = out, errOut
	t.Cleanup(func() {
		Output, ErrorOutput = oldOut, oldErr
	})
	return root, out, errOut
}

func TestRegistryAndHelp(t *testing.T) {
	want := []string{
		"install", "migrate", "migrate:status", "migrate:rollback", "db:seed",
		"user:create", "user:password", "queue:work", "schedule:run", "schedule:list",
		"about", "user:list", "key:generate", "session:cleanup", "cache:clear", "cache:stats", "media:prune", "assets:build",
		"queue:stats", "queue:failed", "queue:retry", "queue:forget", "queue:flush",
		"make:model", "make:service", "make:command", "make:job", "make:listener",
		"make:migration", "make:test", "make:controller", "make:middleware",
	}
	all := All()
	if len(all) < len(want) {
		t.Fatalf("已注册命令数量 = %d, 至少应有 %d", len(all), len(want))
	}
	for _, name := range want {
		cmd, ok := Lookup(name)
		if !ok || cmd == nil {
			t.Errorf("命令 %q 未注册", name)
			continue
		}
		if cmd.Usage == "" || cmd.Summary == "" || cmd.Run == nil {
			t.Errorf("命令 %q 定义不完整: %+v", name, cmd)
		}
	}
	// All 按名称排序
	for i := 1; i < len(all); i++ {
		if all[i-1].Name > all[i].Name {
			t.Errorf("All() 未按名称排序: %s > %s", all[i-1].Name, all[i].Name)
		}
	}
	var buf bytes.Buffer
	PrintHelp(&buf, "")
	help := buf.String()
	for _, s := range []string{"wmcms vdev", "应用命令", "install", "queue:work", "schedule:list", "assets:build", "框架命令（由 webmango 提供）", "start [-d]", "route:list", "环境变量", "DATABASE_PATH", "FRONTEND_MANIFEST"} {
		if !strings.Contains(help, s) {
			t.Errorf("帮助信息缺少 %q", s)
		}
	}
	buf.Reset()
	PrintHelp(&buf, "9.9.9")
	if !strings.Contains(buf.String(), "wmcms v9.9.9") {
		t.Error("PrintHelp 未使用传入的版本号")
	}
}

func TestParseFlagsAndPassword(t *testing.T) {
	_, _, errOut := isolateCmdEnv(t)
	fs := newFlagSet("demo")
	fs.Bool("once", false, "")
	if ok, code := parseFlags(fs, []string{"--unknown"}); ok || code != 2 {
		t.Errorf("未知参数应返回 (false, 2)，得到 (%v, %d)", ok, code)
	}
	if !strings.Contains(errOut.String(), "参数错误") {
		t.Errorf("未知参数应写入错误输出: %q", errOut.String())
	}
	fs = newFlagSet("demo")
	if ok, code := parseFlags(fs, []string{"-h"}); ok || code != 0 {
		t.Errorf("-h 应返回 (false, 0)，得到 (%v, %d)", ok, code)
	}
	fs = newFlagSet("demo")
	if ok, code := parseFlags(fs, []string{"extra"}); ok || code != 2 {
		t.Errorf("多余位置参数应返回 (false, 2)，得到 (%v, %d)", ok, code)
	}
	pw, err := generatePassword()
	if err != nil {
		t.Fatalf("generatePassword: %v", err)
	}
	if len(pw) != 16 {
		t.Errorf("随机密码长度 = %d, want 16", len(pw))
	}
	pw2, _ := generatePassword()
	if pw == pw2 {
		t.Error("两次生成的随机密码不应相同")
	}
	if strings.ContainsAny(pw, "0O1lI") {
		t.Errorf("随机密码不应包含易混淆字符: %q", pw)
	}
}

func TestInstallMigrateAndSeedCommands(t *testing.T) {
	ctx := context.Background()
	base, out, errOut := isolateCmdEnv(t)

	// install --demo：迁移 + 管理员 + 示例数据
	code := DispatchRun(ctx, base, "install", "--demo", "--email", "boss@example.com", "--password", "boss12345", "--name", "老板")
	if code != 0 {
		t.Fatalf("install 退出码 = %d, stderr=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"已执行 11 个数据库迁移", "已创建管理员：老板 <boss@example.com>（管理员）", "示例数据：新增分类 4、标签 6、文章 7、页面 3", "安装完成"} {
		if !strings.Contains(text, want) {
			t.Errorf("install 输出缺少 %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "初始密码") {
		t.Error("显式传入密码时不应打印随机密码")
	}

	// 二次 install：迁移跳过、管理员跳过、示例数据幂等
	out.Reset()
	code = DispatchRun(ctx, base, "install", "--demo")
	if code != 0 {
		t.Fatalf("二次 install 退出码 = %d, stderr=%s", code, errOut.String())
	}
	text = out.String()
	for _, want := range []string{"数据库已是最新状态", "已存在 1 个用户，跳过创建管理员", "跳过已存在文章 7 篇"} {
		if !strings.Contains(text, want) {
			t.Errorf("二次 install 输出缺少 %q:\n%s", want, text)
		}
	}

	// migrate:status 显示全部 Ran
	out.Reset()
	if code := DispatchRun(ctx, base, "migrate:status"); code != 0 {
		t.Fatalf("migrate:status 退出码 = %d", code)
	}
	text = out.String()
	for _, want := range []string{"VERSION", "NAME", "STATUS", "BATCH", "APPLIED_AT", "Ran", "全部已应用"} {
		if !strings.Contains(text, want) {
			t.Errorf("migrate:status 输出缺少 %q:\n%s", want, text)
		}
	}

	// migrate 再次执行无操作
	out.Reset()
	if code := DispatchRun(ctx, base, "migrate"); code != 0 {
		t.Fatalf("migrate 退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "没有待执行的迁移") {
		t.Errorf("migrate 重复执行输出异常: %s", out.String())
	}

	// db:seed 幂等提示
	out.Reset()
	if code := DispatchRun(ctx, base, "db:seed"); code != 0 {
		t.Fatalf("db:seed 退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "跳过已存在文章 7 篇") || !strings.Contains(out.String(), "示例内容已存在") {
		t.Errorf("db:seed 幂等输出异常: %s", out.String())
	}

	// migrate:rollback 回滚全部（同一批次）
	out.Reset()
	if code := DispatchRun(ctx, base, "migrate:rollback", "--steps", "1"); code != 0 {
		t.Fatalf("migrate:rollback 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已回滚 11 个迁移") {
		t.Errorf("migrate:rollback 输出异常: %s", out.String())
	}
	// 空库回滚提示
	out.Reset()
	if code := DispatchRun(ctx, base, "migrate:rollback"); code != 0 {
		t.Fatalf("空库回滚退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "没有可回滚的迁移") {
		t.Errorf("空库回滚输出异常: %s", out.String())
	}
	// 非法 --steps
	if code := DispatchRun(ctx, base, "migrate:rollback", "--steps", "0"); code != 2 {
		t.Errorf("--steps 0 退出码 = %d, want 2", code)
	}
	// 回滚后用户表不存在：再安装时迁移会重建并创建管理员
	if code := DispatchRun(ctx, base, "install", "--demo"); code != 0 {
		t.Fatalf("回滚后重新 install 退出码 = %d, stderr=%s", code, errOut.String())
	}
}

func TestUserCommands(t *testing.T) {
	ctx := context.Background()
	base, out, errOut := isolateCmdEnv(t)
	if code := DispatchRun(ctx, base, "migrate"); code != 0 {
		t.Fatalf("migrate 失败: %s", errOut.String())
	}

	// 缺少邮箱 → 2
	if code := DispatchRun(ctx, base, "user:create"); code != 2 {
		t.Errorf("user:create 缺邮箱退出码 = %d, want 2", code)
	}
	out.Reset()
	code := DispatchRun(ctx, base, "user:create", "--email", "Writer@Example.com", "--password", "writer12345", "--name", "写手")
	if code != 0 {
		t.Fatalf("user:create 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已创建用户") || !strings.Contains(out.String(), "writer@example.com") || !strings.Contains(out.String(), "编辑") {
		t.Errorf("user:create 输出异常: %s", out.String())
	}
	// 重复邮箱失败
	errOut.Reset()
	if code := DispatchRun(ctx, base, "user:create", "--email", "writer@example.com", "--password", "writer12345"); code != 1 {
		t.Errorf("重复邮箱退出码 = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "创建用户失败") {
		t.Errorf("重复邮箱应输出错误: %s", errOut.String())
	}
	// 不传密码：随机生成并打印
	out.Reset()
	if code := DispatchRun(ctx, base, "user:create", "--email", "random@example.com"); code != 0 {
		t.Fatalf("随机密码 user:create 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "随机密码：") {
		t.Errorf("随机密码应被打印: %s", out.String())
	}

	// 确认新用户可以用创建的密码登录
	loginOK := func(email, password string) bool {
		t.Helper()
		env, err := openApp(base)
		if err != nil {
			t.Fatalf("openApp: %v", err)
		}
		defer env.close()
		auth, err := webman.Resolve[*services.Auth]()
		if err != nil {
			t.Fatalf("resolve auth: %v", err)
		}
		_, err = auth.Login(ctx, email, password)
		return err == nil
	}
	if !loginOK("writer@example.com", "writer12345") {
		t.Error("user:create 创建的密码应可登录")
	}

	// user:password：重置密码
	out.Reset()
	if code := DispatchRun(ctx, base, "user:password", "--email", "writer@example.com", "--password", "newpass12345"); code != 0 {
		t.Fatalf("user:password 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已重置 writer@example.com 的密码") {
		t.Errorf("user:password 输出异常: %s", out.String())
	}
	if loginOK("writer@example.com", "writer12345") {
		t.Error("旧密码重置后不应仍可登录")
	}
	if !loginOK("writer@example.com", "newpass12345") {
		t.Error("重置后的新密码应可登录")
	}
	// 不存在的用户
	errOut.Reset()
	if code := DispatchRun(ctx, base, "user:password", "--email", "ghost@example.com", "--password", "newpass12345"); code != 1 {
		t.Errorf("不存在用户退出码 = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "用户不存在") {
		t.Errorf("不存在用户应输出错误: %s", errOut.String())
	}
	// 缺少邮箱
	if code := DispatchRun(ctx, base, "user:password"); code != 2 {
		t.Errorf("user:password 缺邮箱退出码 = %d, want 2", code)
	}
}

func TestWorkerCommands(t *testing.T) {
	ctx := context.Background()
	base, out, errOut := isolateCmdEnv(t)
	if code := DispatchRun(ctx, base, "install"); code != 0 {
		t.Fatalf("install 失败: %s", errOut.String())
	}

	// schedule:list
	out.Reset()
	if code := DispatchRun(ctx, base, "schedule:list"); code != 0 {
		t.Fatalf("schedule:list 退出码 = %d, stderr=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"NAME", "EXPRESSION", "DESCRIPTION", "publish-scheduled", "prune-failed-jobs", "trade-maintenance", "follow-reminders", "health-monitor", "共 5 个定时任务"} {
		if !strings.Contains(text, want) {
			t.Errorf("schedule:list 输出缺少 %q:\n%s", want, text)
		}
	}

	// schedule:run：空库无到期任务，清理 0 条失败任务
	out.Reset()
	if code := DispatchRun(ctx, base, "schedule:run"); code != 0 {
		t.Fatalf("schedule:run 退出码 = %d, stderr=%s", code, errOut.String())
	}
	text = out.String()
	for _, want := range []string{"publish-scheduled: 没有到期的定时文章", "prune-failed-jobs: 清理了 0 条失败任务"} {
		if !strings.Contains(text, want) {
			t.Errorf("schedule:run 输出缺少 %q:\n%s", want, text)
		}
	}

	// queue:work --once：空队列立即退出
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:work", "--once"); code != 0 {
		t.Fatalf("queue:work --once 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "暂无到期任务") {
		t.Errorf("queue:work --once 输出异常: %s", out.String())
	}
	// 指定队列名
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:work", "--once", "--queue", "empty-q", "--sleep", "10ms"); code != 0 {
		t.Fatalf("指定队列 queue:work --once 退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "队列 empty-q 暂无到期任务") {
		t.Errorf("指定队列输出异常: %s", out.String())
	}
}
