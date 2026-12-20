package commands

import (
	"context"
	"go/format"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/bootstrap"
	"github.com/momochong0/wmcms/services"
)

// seedFailedJob 在隔离数据库中制造一条失败任务（尝试 3 次均因处理器未注册而失败），返回任务 ID。
func seedFailedJob(t *testing.T, base, jobName string) int64 {
	t.Helper()
	env, err := openApp(base)
	if err != nil {
		t.Fatalf("openApp: %v", err)
	}
	defer env.close()
	q, err := webman.Resolve[*services.Queue]()
	if err != nil {
		t.Fatalf("解析队列服务失败: %v", err)
	}
	now := time.Unix(1_700_000_000, 0)
	q.SetClock(func() time.Time { return now })
	id, err := q.Dispatch(context.Background(), jobName, map[string]any{"demo": true})
	if err != nil {
		t.Fatalf("派发失败任务失败: %v", err)
	}
	for i := 0; i < 3; i++ {
		res, err := q.WorkOnce(context.Background())
		if err != nil {
			t.Fatalf("第 %d 次执行任务失败: %v", i+1, err)
		}
		if !res.Processed || res.JobID != id {
			t.Fatalf("第 %d 次未处理到目标任务: %+v", i+1, res)
		}
		if i == 2 && !res.Failed {
			t.Fatalf("第 3 次执行应标记为失败: %+v", res)
		}
		now = now.Add(2 * time.Hour)
	}
	if st, err := q.Stats(context.Background()); err != nil || st.Failed < 1 {
		t.Fatalf("未生成失败任务: stats=%+v err=%v", st, err)
	}
	return id
}

func TestPlatformCommands(t *testing.T) {
	ctx := context.Background()
	base, out, errOut := isolateCmdEnv(t)

	if code := DispatchRun(ctx, base, "migrate"); code != 0 {
		t.Fatalf("migrate 失败: %s", errOut.String())
	}

	// about
	out.Reset()
	if code := DispatchRun(ctx, base, "about"); code != 0 {
		t.Fatalf("about 退出码 = %d, stderr=%s", code, errOut.String())
	}
	about := out.String()
	for _, want := range []string{
		"wmcms v" + bootstrap.Version, "Go 版本:", "应用根目录:", "数据库:", "缓存驱动: file",
		"队列: default", "最大尝试 3 次", "退避基数 10s",
	} {
		if !strings.Contains(about, want) {
			t.Errorf("about 输出缺少 %q:\n%s", want, about)
		}
	}

	// user:list 空库提示
	out.Reset()
	if code := DispatchRun(ctx, base, "user:list"); code != 0 {
		t.Fatalf("user:list 退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "暂无后台用户") {
		t.Errorf("空库 user:list 输出异常: %s", out.String())
	}
	// 创建用户后列出
	out.Reset()
	if code := DispatchRun(ctx, base, "user:create", "--email", "list@example.com", "--password", "listpass123", "--name", "列表用户"); code != 0 {
		t.Fatalf("user:create 退出码 = %d, stderr=%s", code, errOut.String())
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "user:list"); code != 0 {
		t.Fatalf("user:list 退出码 = %d, stderr=%s", code, errOut.String())
	}
	listText := out.String()
	for _, want := range []string{"ID", "姓名", "邮箱", "角色", "状态", "最后登录", "列表用户", "list@example.com", "编辑", "启用", "共 1 个用户"} {
		if !strings.Contains(listText, want) {
			t.Errorf("user:list 输出缺少 %q:\n%s", want, listText)
		}
	}

	// key:generate --show 只打印 64 位十六进制密钥，两次不同
	out.Reset()
	if code := DispatchRun(ctx, base, "key:generate", "--show"); code != 0 {
		t.Fatalf("key:generate --show 退出码 = %d", code)
	}
	firstKey := strings.TrimSpace(out.String())
	if len(firstKey) != 64 || strings.Contains(firstKey, ":") {
		t.Errorf("--show 应输出 64 位十六进制密钥，得到 %q", firstKey)
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "key:generate", "--show"); code != 0 {
		t.Fatalf("二次 key:generate --show 退出码 = %d", code)
	}
	secondKey := strings.TrimSpace(out.String())
	if secondKey == firstKey || len(secondKey) != 64 {
		t.Errorf("两次 key:generate --show 应生成不同密钥: %q / %q", firstKey, secondKey)
	}
	if _, err := os.Stat(filepath.Join(base, ".env")); err == nil {
		// 仓库根目录不应被 --show 写入 .env；若开发者本地已有 .env 也不修改它。
		data, _ := os.ReadFile(filepath.Join(base, ".env"))
		if strings.Contains(string(data), firstKey) || strings.Contains(string(data), secondKey) {
			t.Error("--show 不应把新密钥写入 .env")
		}
	}

	// key:generate 写入临时目录的 .env 并替换旧 SESSION_SECRET
	envDir := t.TempDir()
	envPath := filepath.Join(envDir, ".env")
	if err := os.WriteFile(envPath, []byte("APP_DEBUG=false\r\nSESSION_SECRET=old-secret\r\nAPP_URL=http://localhost\r\n"), 0o644); err != nil {
		t.Fatalf("写入临时 .env 失败: %v", err)
	}
	out.Reset()
	if code := DispatchRun(ctx, envDir, "key:generate"); code != 0 {
		t.Fatalf("key:generate 退出码 = %d, stderr=%s", code, errOut.String())
	}
	envData, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("读取临时 .env 失败: %v", err)
	}
	envText := string(envData)
	if strings.Contains(envText, "old-secret") || strings.Count(envText, "SESSION_SECRET=") != 1 {
		t.Errorf(".env 应替换旧的 SESSION_SECRET: %q", envText)
	}
	if !strings.Contains(envText, "APP_URL=http://localhost") || strings.Contains(envText, "\r") {
		t.Errorf(".env 其它配置应保留且使用 LF: %q", envText)
	}
	if !strings.Contains(out.String(), "已生成新的 SESSION_SECRET") {
		t.Errorf("key:generate 输出异常: %s", out.String())
	}

	// session:cleanup
	out.Reset()
	if code := DispatchRun(ctx, base, "session:cleanup"); code != 0 {
		t.Fatalf("session:cleanup 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已清理过期会话 0 条、过期记住我令牌 0 条") {
		t.Errorf("session:cleanup 输出异常: %s", out.String())
	}

	// cache:stats / cache:clear
	out.Reset()
	if code := DispatchRun(ctx, base, "cache:stats"); code != 0 {
		t.Fatalf("cache:stats 退出码 = %d, stderr=%s", code, errOut.String())
	}
	statsText := out.String()
	for _, want := range []string{"驱动: file", "前缀: wmcms:", "默认 TTL: 5m0s", "条目数: 0"} {
		if !strings.Contains(statsText, want) {
			t.Errorf("cache:stats 输出缺少 %q:\n%s", want, statsText)
		}
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "cache:clear"); code != 0 {
		t.Fatalf("cache:clear 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已清空缓存（驱动=file，前缀=wmcms:）") {
		t.Errorf("cache:clear 输出异常: %s", out.String())
	}

	// media:prune --dry-run 与正式清理孤立文件
	uploads := os.Getenv("UPLOADS_DIR")
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatalf("创建上传目录失败: %v", err)
	}
	orphan := strings.Repeat("a", 32) + ".jpg"
	orphanPath := filepath.Join(uploads, orphan)
	if err := os.WriteFile(orphanPath, []byte("jpeg"), 0o644); err != nil {
		t.Fatalf("写入孤立文件失败: %v", err)
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "media:prune", "--dry-run"); code != 0 {
		t.Fatalf("media:prune --dry-run 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "孤立文件 1 个（未删除）") || !strings.Contains(out.String(), "媒体记录缺失磁盘文件 0 条") {
		t.Errorf("media:prune --dry-run 输出异常: %s", out.String())
	}
	if _, err := os.Stat(orphanPath); err != nil {
		t.Errorf("--dry-run 不应删除孤立文件: %v", err)
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "media:prune"); code != 0 {
		t.Fatalf("media:prune 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已清理孤立文件 1 个") {
		t.Errorf("media:prune 输出异常: %s", out.String())
	}
	if _, err := os.Stat(orphanPath); !os.IsNotExist(err) {
		t.Errorf("正式清理后孤立文件应被删除: %v", err)
	}
}

// hasTableRow 判断文本中是否存在字段序列与给定值一致的一行（忽略表格对齐产生的空白差异）。
func hasTableRow(text string, fields ...string) bool {
	want := strings.Join(fields, " ")
	for _, line := range strings.Split(text, "\n") {
		if strings.Join(strings.Fields(line), " ") == want {
			return true
		}
	}
	return false
}

func TestQueueManagementCommands(t *testing.T) {
	ctx := context.Background()
	base, out, errOut := isolateCmdEnv(t)
	if code := DispatchRun(ctx, base, "migrate"); code != 0 {
		t.Fatalf("migrate 失败: %s", errOut.String())
	}

	// 空队列
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:stats"); code != 0 {
		t.Fatalf("queue:stats 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if text := out.String(); !hasTableRow(text, "QUEUE", "PENDING", "RESERVED", "FAILED", "TOTAL") || !hasTableRow(text, "default", "0", "0", "0", "0") {
		t.Errorf("空队列 queue:stats 输出异常: %q", text)
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:failed"); code != 0 {
		t.Fatalf("queue:failed 退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "没有失败任务") {
		t.Errorf("空队列 queue:failed 输出异常: %s", out.String())
	}

	id1 := seedFailedJob(t, base, "missing.job.one")
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:stats"); code != 0 {
		t.Fatalf("queue:stats 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if text := out.String(); !hasTableRow(text, "default", "0", "0", "1", "1") {
		t.Errorf("失败任务 queue:stats 输出异常: %s", text)
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:failed"); code != 0 {
		t.Fatalf("queue:failed 退出码 = %d, stderr=%s", code, errOut.String())
	}
	failedText := out.String()
	for _, want := range []string{"ID", "JOB", "QUEUE", "ATTEMPTS", "FAILED_AT", "ERROR", "missing.job.one", "未注册的任务处理器", "3/3", "第 1 页，每页 15 条，共 1 条失败任务"} {
		if !strings.Contains(failedText, want) {
			t.Errorf("queue:failed 输出缺少 %q:\n%s", want, failedText)
		}
	}

	// queue:retry 参数与不存在 ID
	if code := DispatchRun(ctx, base, "queue:retry"); code != 2 {
		t.Errorf("queue:retry 缺参数退出码 = %d, want 2", code)
	}
	errOut.Reset()
	if code := DispatchRun(ctx, base, "queue:retry", "--id", "999999"); code != 1 {
		t.Errorf("queue:retry 不存在 ID 退出码 = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "失败任务 #999999 不存在") {
		t.Errorf("queue:retry 不存在提示异常: %s", errOut.String())
	}
	// queue:retry --all 重新入队
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:retry", "--all"); code != 0 {
		t.Fatalf("queue:retry --all 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已重新入队 1 条失败任务") {
		t.Errorf("queue:retry --all 输出异常: %s", out.String())
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:stats"); code != 0 {
		t.Fatalf("queue:stats 退出码 = %d", code)
	}
	if !hasTableRow(out.String(), "default", "1", "0", "0", "1") {
		t.Errorf("重试后应回到待执行队列: %s", out.String())
	}
	_ = id1

	// queue:retry --id
	id2 := seedFailedJob(t, base, "missing.job.two")
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:retry", "--id", "0"); code != 2 {
		t.Errorf("queue:retry --id 0 退出码 = %d, want 2", code)
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:retry", "--id", formatInt(id2)); code != 0 {
		t.Fatalf("queue:retry --id 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已重新入队任务 #") {
		t.Errorf("queue:retry --id 输出异常: %s", out.String())
	}

	// queue:forget
	if code := DispatchRun(ctx, base, "queue:forget"); code != 2 {
		t.Errorf("queue:forget 缺 --id 退出码 = %d, want 2", code)
	}
	id3 := seedFailedJob(t, base, "missing.job.three")
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:forget", "--id", formatInt(id3)); code != 0 {
		t.Fatalf("queue:forget 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已删除失败任务 #") {
		t.Errorf("queue:forget 输出异常: %s", out.String())
	}
	errOut.Reset()
	if code := DispatchRun(ctx, base, "queue:forget", "--id", formatInt(id3)); code != 1 {
		t.Errorf("重复 queue:forget 退出码 = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "不存在") {
		t.Errorf("重复 queue:forget 提示异常: %s", errOut.String())
	}

	// queue:flush 需要 --force
	if code := DispatchRun(ctx, base, "queue:flush"); code != 2 {
		t.Errorf("queue:flush 无 --force 退出码 = %d, want 2", code)
	}
	errOut.Reset()
	if code := DispatchRun(ctx, base, "queue:flush"); code != 2 || !strings.Contains(errOut.String(), "--force") {
		t.Errorf("queue:flush 无 --force 应提示需要 --force: code=%d err=%s", code, errOut.String())
	}
	seedFailedJob(t, base, "missing.job.four")
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:flush", "--force"); code != 0 {
		t.Fatalf("queue:flush --force 退出码 = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已清空 1 条失败任务") {
		t.Errorf("queue:flush --force 输出异常: %s", out.String())
	}
	out.Reset()
	if code := DispatchRun(ctx, base, "queue:flush", "--force"); code != 0 {
		t.Fatalf("二次 queue:flush --force 退出码 = %d", code)
	}
	if !strings.Contains(out.String(), "已清空 0 条失败任务") {
		t.Errorf("空队列 flush 输出异常: %s", out.String())
	}
}

func TestSplitIdentifier(t *testing.T) {
	cases := []struct {
		raw, pascal, snake string
		ok                 bool
	}{
		{"userProfile", "UserProfile", "user_profile", true},
		{"user-profile", "UserProfile", "user_profile", true},
		{"blog_post", "BlogPost", "blog_post", true},
		{"OrderItem2", "OrderItem2", "order_item2", true},
		{"demo:sync", "DemoSync", "demo_sync", true},
		{"foo--bar", "FooBar", "foo_bar", true},
		{"", "", "", false},
		{"123abc", "", "", false},
		{"中文名称", "", "", false},
		{"---", "", "", false},
		{"type", "", "", false},
	}
	for _, tc := range cases {
		p, s, ok := splitIdentifier(tc.raw)
		if p != tc.pascal || s != tc.snake || ok != tc.ok {
			t.Errorf("splitIdentifier(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.raw, p, s, ok, tc.pascal, tc.snake, tc.ok)
		}
	}
}

func assertGeneratedGo(t *testing.T, path string, wants ...string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取生成文件 %s 失败: %v", path, err)
	}
	if _, err := format.Source(data); err != nil {
		t.Fatalf("生成文件 %s 不是合法 Go 源码: %v\n%s", path, err, data)
	}
	for _, want := range wants {
		if !strings.Contains(string(data), want) {
			t.Errorf("生成文件 %s 缺少 %q:\n%s", path, want, data)
		}
	}
}

func TestGeneratorCommands(t *testing.T) {
	ctx := context.Background()
	_, out, errOut := isolateCmdEnv(t)
	base := t.TempDir()

	cases := []struct {
		cmd      string
		name     string
		rel      string
		contains []string
	}{
		{"make:model", "userProfile", "models/user_profile.go", []string{"package models", "type UserProfile struct", "func (UserProfile) TableName() string { return \"user_profiles\" }"}},
		{"make:service", "billing", "services/billing.go", []string{"package services", "type BillingService struct", "func NewBillingService() *BillingService", "func (s *BillingService) Ping(ctx context.Context) error"}},
		{"make:command", "demo:sync", "commands/demo_sync.go", []string{"package commands", "init()", "Name:    \"demo:sync\"", "func runDemoSync(ctx context.Context, base string, args []string) int"}},
		{"make:job", "sync.media", "jobs/sync_media.go", []string{"package jobs", "const SyncMediaJob = \"sync.media\"", "type SyncMediaJobPayload struct", "func RegisterSyncMedia(q *services.Queue)"}},
		{"make:listener", "user.created", "listeners/user_created.go", []string{"package listeners", "func RegisterUserCreated(d *event.Dispatcher)", "d.On(\"user.created\""}},
		{"make:test", "orderFlow", "tests/feature/order_flow_test.go", []string{"package feature_test", "func TestOrderFlow(t *testing.T)", "env := newTestEnv(t, false)"}},
		{"make:controller", "product", "handlers/product/product.go", []string{"package product", "type Handler struct", "func New() *Handler", "func (h *Handler) Index(c *webman.Context) error"}},
		{"make:middleware", "authGuard", "middleware/auth_guard.go", []string{"package middleware", "func AuthGuardMiddleware() webman.Middleware", "return next(c)"}},
	}
	for _, tc := range cases {
		out.Reset()
		errOut.Reset()
		if code := DispatchRun(ctx, base, tc.cmd, tc.name); code != 0 {
			t.Fatalf("%s %s 退出码 = %d, stderr=%s", tc.cmd, tc.name, code, errOut.String())
		}
		if !strings.Contains(out.String(), "已生成 "+tc.rel) {
			t.Errorf("%s 输出缺少生成提示:\n%s", tc.cmd, out.String())
		}
		path := filepath.Join(base, filepath.FromSlash(tc.rel))
		assertGeneratedGo(t, path, tc.contains...)

		// 已存在且未指定 --force：退出码 1，不覆盖
		if err := os.WriteFile(path, []byte("// marker: keep\n"), 0o644); err != nil {
			t.Fatalf("写入覆盖标记失败: %v", err)
		}
		errOut.Reset()
		if code := DispatchRun(ctx, base, tc.cmd, tc.name); code != 1 {
			t.Errorf("%s 重复生成退出码 = %d, want 1", tc.cmd, code)
		}
		if !strings.Contains(errOut.String(), "文件已存在") || !strings.Contains(errOut.String(), "--force") {
			t.Errorf("%s 重复生成提示异常: %s", tc.cmd, errOut.String())
		}
		if data, _ := os.ReadFile(path); string(data) != "// marker: keep\n" {
			t.Errorf("%s 未指定 --force 不应覆盖已有文件: %q", tc.cmd, data)
		}
		// --force 覆盖（名称放在参数之后也应支持）
		if code := DispatchRun(ctx, base, tc.cmd, tc.name, "--force"); code != 0 {
			t.Fatalf("%s --force 退出码 = %d, stderr=%s", tc.cmd, code, errOut.String())
		}
		assertGeneratedGo(t, path, tc.contains...)

		// 非法名称：退出码 2
		errOut.Reset()
		badName := "123bad"
		if code := DispatchRun(ctx, base, tc.cmd, badName); code != 2 {
			t.Errorf("%s 非法名称退出码 = %d, want 2", tc.cmd, code)
		}
		if !strings.Contains(errOut.String(), "无效名称") {
			t.Errorf("%s 非法名称提示异常: %s", tc.cmd, errOut.String())
		}
		// 缺少名称：退出码 2
		errOut.Reset()
		if code := DispatchRun(ctx, base, tc.cmd); code != 2 {
			t.Errorf("%s 缺名称退出码 = %d, want 2", tc.cmd, code)
		}
		if !strings.Contains(errOut.String(), "用法: wmcms "+tc.cmd) {
			t.Errorf("%s 缺名称提示异常: %s", tc.cmd, errOut.String())
		}
	}

	// 名称写在选项后（--force 在前）
	flagFirst := "make:model"
	if code := DispatchRun(ctx, base, flagFirst, "--force", "flagFirst"); code != 0 {
		t.Fatalf("%s --force 在前退出码 = %d, stderr=%s", flagFirst, code, errOut.String())
	}
	assertGeneratedGo(t, filepath.Join(base, "models", "flag_first.go"), "type FlagFirst struct")

	// make:migration：文件名带时间戳并自动注册
	out.Reset()
	errOut.Reset()
	if code := DispatchRun(ctx, base, "make:migration", "create_events_table"); code != 0 {
		t.Fatalf("make:migration 退出码 = %d, stderr=%s", code, errOut.String())
	}
	matches, err := filepath.Glob(filepath.Join(base, "database", "migrations", "*_create_events_table.go"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("make:migration 应生成 1 个迁移文件，得到 %v, err=%v", matches, err)
	}
	assertGeneratedGo(t, matches[0], "package migrations", "func init()", "Register(database.Migration{", "Version:", "Name:    \"create_events_table\"")
}

func formatInt(v int64) string { return strconv.FormatInt(v, 10) }
