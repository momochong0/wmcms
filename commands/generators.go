package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

func init() {
	Register(&Command{Name: "make:model", Usage: "make:model <Name> [--force]", Summary: "生成 models 包中的新模型骨架", Run: runMakeModel})
	Register(&Command{Name: "make:service", Usage: "make:service <Name> [--force]", Summary: "生成 services 包中的新服务骨架", Run: runMakeService})
	Register(&Command{Name: "make:command", Usage: "make:command <Name> [--force]", Summary: "生成 commands 包中的新 CLI 命令骨架", Run: runMakeCommand})
	Register(&Command{Name: "make:job", Usage: "make:job <Name> [--force]", Summary: "生成 jobs 包中的队列任务载荷与注册函数骨架", Run: runMakeJob})
	Register(&Command{Name: "make:listener", Usage: "make:listener <Name> [--force]", Summary: "生成 listeners 包中的事件监听器骨架", Run: runMakeListener})
	Register(&Command{Name: "make:migration", Usage: "make:migration <Name> [--force]", Summary: "生成 database/migrations 下的新迁移文件（自动注册）", Run: runMakeMigration})
	Register(&Command{Name: "make:test", Usage: "make:test <Name> [--force]", Summary: "生成 tests/feature 下的端到端测试骨架", Run: runMakeTest})
	Register(&Command{Name: "make:controller", Usage: "make:controller <Name> [--force]", Summary: "生成 handlers 下的新处理器包骨架", Run: runMakeController})
	Register(&Command{Name: "make:middleware", Usage: "make:middleware <Name> [--force]", Summary: "生成 middleware 包中的新中间件骨架", Run: runMakeMiddleware})
}

// parseGeneratorFlags 支持「名称在前或在后」的生成器参数解析（如 make:model User --force）。
func parseGeneratorFlags(cmd string, args []string) (target string, force bool, ok bool, code int) {
	fs := newFlagSet(cmd)
	forceFlag := fs.Bool("force", false, "覆盖已存在的文件")
	var flagArgs, pos []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
		} else {
			pos = append(pos, a)
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return "", false, false, 0
		}
		errf("参数错误: %v", err)
		return "", false, false, 2
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		errf("用法: wmcms %s <Name> [--force]", cmd)
		return "", false, false, 2
	}
	return strings.TrimSpace(pos[0]), *forceFlag, true, 0
}

// splitIdentifier 把名称拆分为 ASCII 单词，并生成 PascalCase 与 snake_case 标识符。
func splitIdentifier(raw string) (pascal, snake string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	for _, r := range raw {
		if r > unicode.MaxASCII {
			return "", "", false
		}
	}
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = nil
		}
	}
	for i, r := range raw {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlnum {
			flush()
			continue
		}
		if i > 0 && r >= 'A' && r <= 'Z' && len(cur) > 0 {
			prev := cur[len(cur)-1]
			if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	if len(words) == 0 {
		return "", "", false
	}
	first := words[0]
	if first[0] >= '0' && first[0] <= '9' {
		return "", "", false
	}
	var p, s strings.Builder
	for i, w := range words {
		lower := strings.ToLower(w)
		if i > 0 {
			s.WriteByte('_')
		}
		s.WriteString(lower)
		p.WriteString(strings.ToUpper(lower[:1]) + lower[1:])
	}
	if !token.IsIdentifier(p.String()) || token.IsKeyword(strings.ToLower(s.String())) {
		return "", "", false
	}
	return p.String(), s.String(), true
}

func scaffoldNames(cmd, raw string) (pascal, snake string, ok bool) {
	raw = strings.TrimSpace(raw)
	validChars := raw != ""
	for _, r := range raw {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlnum && !strings.ContainsRune("_-:.", r) {
			validChars = false
			break
		}
	}
	if !validChars {
		errf("无效名称 %q：请使用 ASCII 字母、数字与 - _ : . 分隔符，且不能以数字开头", raw)
		return "", "", false
	}
	pascal, snake, ok = splitIdentifier(raw)
	if !ok || token.IsKeyword(snake) {
		errf("无效名称 %q：请使用 ASCII 字母、数字与 - _ : . 分隔符，且不能以数字开头", raw)
		return "", "", false
	}
	return pascal, snake, true
}

// writeScaffold 格式化（Go 文件）并写入生成的骨架文件，已存在默认不覆盖。
func writeScaffold(base, rel, content string, force bool) int {
	if strings.HasSuffix(rel, ".go") {
		formatted, err := format.Source([]byte(content))
		if err != nil {
			errf("生成代码格式化失败（%s）: %v", rel, err)
			return 1
		}
		content = string(formatted)
	}
	full := filepath.Join(base, filepath.FromSlash(rel))
	if !force {
		if _, err := os.Stat(full); err == nil {
			errf("文件已存在: %s（使用 --force 可覆盖）", rel)
			return 1
		}
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		errf("创建目录失败: %v", err)
		return 1
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		errf("写入文件失败: %v", err)
		return 1
	}
	outf("✓ 已生成 %s", rel)
	return 0
}

func fillTemplate(tpl string, pairs ...string) string {
	for i := 0; i+1 < len(pairs); i += 2 {
		tpl = strings.ReplaceAll(tpl, pairs[i], pairs[i+1])
	}
	// @@BT@@ 占位符用于在模板中表示 Go 结构体标签的反引号。
	return strings.ReplaceAll(tpl, "@@BT@@", "\x60")
}

func pluralize(snake string) string {
	if strings.HasSuffix(snake, "s") {
		return snake + "es"
	}
	return snake + "s"
}

func runMakeModel(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:model", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:model", raw)
	if !ok {
		return 2
	}
	tpl := `package models

import "time"

// __PASCAL__ 是 __SNAKE__ 表的领域模型（可按业务补充字段与校验）。
type __PASCAL__ struct {
	ID        int64     @@BT@@db:"id" orm:"pk" json:"id"@@BT@@
	Name      string    @@BT@@db:"name" json:"name"@@BT@@
	CreatedAt time.Time @@BT@@db:"created_at" json:"created_at"@@BT@@
	UpdatedAt time.Time @@BT@@db:"updated_at" json:"updated_at"@@BT@@
}

// TableName 返回默认表名（可按需修改）。
func (__PASCAL__) TableName() string { return "__TABLE__" }
`
	content := fillTemplate(tpl, "__PASCAL__", pascal, "__SNAKE__", snake, "__TABLE__", pluralize(snake))
	return writeScaffold(base, "models/"+snake+".go", content, force)
}

func runMakeService(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:service", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:service", raw)
	if !ok {
		return 2
	}
	typeName := pascal + "Service"
	tpl := `package services

import "context"

// __TYPE__ 是 __SNAKE__ 业务服务（在 bootstrap.Setup 中通过 webman.Set 注册）。
type __TYPE__ struct{}

// New__TYPE__ 创建服务。
func New__TYPE__() *__TYPE__ { return &__TYPE__{} }

// Ping 用于占位验证上下文是否已取消；实现业务后请替换为真实方法。
func (s *__TYPE__) Ping(ctx context.Context) error { return ctx.Err() }
`
	content := fillTemplate(tpl, "__TYPE__", typeName, "__SNAKE__", snake)
	return writeScaffold(base, "services/"+snake+".go", content, force)
}

func runMakeCommand(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:command", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:command", raw)
	if !ok {
		return 2
	}
	cmdName := raw
	tpl := `package commands

import "context"

func init() {
	Register(&Command{
		Name:    "__RAW__",
		Usage:   "__RAW__",
		Summary: "TODO：描述 __RAW__ 命令",
		Run:     run__PASCAL__,
	})
}

func run__PASCAL__(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("__RAW__")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	_ = ctx
	_ = base
	outf("TODO：实现 __RAW__ 命令")
	return 0
}
`
	content := fillTemplate(tpl, "__RAW__", cmdName, "__PASCAL__", pascal)
	return writeScaffold(base, "commands/"+snake+".go", content, force)
}

func runMakeJob(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:job", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:job", raw)
	if !ok {
		return 2
	}
	tpl := `package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/momochong0/wmcms/services"
)

// __PASCAL__Job 是队列任务名称。
const __PASCAL__Job = "__RAW__"

// __PASCAL__JobPayload 是 __PASCAL__Job 的任务负载。
type __PASCAL__JobPayload struct {
	ID int64 @@BT@@json:"id"@@BT@@
}

// Register__PASCAL__ 向队列注册任务处理器；请在 jobs.RegisterAll 中调用本函数。
func Register__PASCAL__(q *services.Queue) {
	q.Register(__PASCAL__Job, func(ctx context.Context, payload json.RawMessage) error {
		var p __PASCAL__JobPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("解析任务负载失败: %w", err)
		}
		_ = ctx
		_ = p
		// TODO：实现任务处理逻辑
		return nil
	})
}
`
	content := fillTemplate(tpl, "__PASCAL__", pascal, "__RAW__", raw, "__SNAKE__", snake)
	return writeScaffold(base, "jobs/"+snake+".go", content, force)
}

func runMakeListener(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:listener", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:listener", raw)
	if !ok {
		return 2
	}
	eventName := raw
	if !strings.Contains(eventName, ".") {
		eventName = snake + ".event"
	}
	tpl := `package listeners

import "github.com/momochong0/webmango/go/event"

// Register__PASCAL__ 订阅 __EVENT__ 事件；请在 listeners.Register 中调用本函数。
func Register__PASCAL__(d *event.Dispatcher) {
	if d == nil {
		return
	}
	d.On("__EVENT__", func(payload any) {
		_ = payload
		// TODO：实现事件处理逻辑
	})
}
`
	content := fillTemplate(tpl, "__PASCAL__", pascal, "__EVENT__", eventName, "__SNAKE__", snake)
	return writeScaffold(base, "listeners/"+snake+".go", content, force)
}

func runMakeMigration(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:migration", args)
	if !ok {
		return code
	}
	_, snake, ok := scaffoldNames("make:migration", raw)
	if !ok {
		return 2
	}
	version := time.Now().Format("20060102_150405")
	tpl := `package migrations

import "github.com/momochong0/wmcms/database"

// 本文件由 make:migration 生成，包初始化时自动注册到 migrations.All()。
func init() {
	Register(database.Migration{
		Version: "__VERSION__",
		Name:    "__NAME__",
		Up: []string{
			"SELECT 1", // TODO：替换为建表/改表 SQL
		},
		Down: []string{
			"SELECT 1", // TODO：替换为可回滚的逆操作 SQL
		},
	})
}
`
	content := fillTemplate(tpl, "__VERSION__", version, "__NAME__", snake)
	rel := fmt.Sprintf("database/migrations/%s_%s.go", version, snake)
	return writeScaffold(base, rel, content, force)
}

func runMakeTest(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:test", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:test", raw)
	if !ok {
		return 2
	}
	tpl := `package feature_test

import (
	"net/http"
	"testing"
)

func Test__PASCAL__(t *testing.T) {
	env := newTestEnv(t, false)
	c := env.client()
	resp := c.get("/")
	mustStatus(t, resp, http.StatusOK)
}
`
	content := fillTemplate(tpl, "__PASCAL__", pascal, "__SNAKE__", snake)
	return writeScaffold(base, "tests/feature/"+snake+"_test.go", content, force)
}

func runMakeController(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:controller", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:controller", raw)
	if !ok {
		return 2
	}
	tpl := `// Package __SNAKE__ 是由 make:controller 生成的处理器包。
package __SNAKE__

import (
	"net/http"

	"github.com/momochong0/webmango/go/webman"
)

// Handler 聚合 __PASCAL__ 处理器依赖。
type Handler struct{}

// New 创建处理器；请在 bootstrap.Setup 中注册并通过路由挂载。
func New() *Handler { return &Handler{} }

// Index 渲染示例响应。
func (h *Handler) Index(c *webman.Context) error {
	return c.HTML(http.StatusOK, "<h1>__PASCAL__</h1>")
}
`
	content := fillTemplate(tpl, "__PASCAL__", pascal, "__SNAKE__", snake)
	return writeScaffold(base, "handlers/"+snake+"/"+snake+".go", content, force)
}

func runMakeMiddleware(ctx context.Context, base string, args []string) int {
	raw, force, ok, code := parseGeneratorFlags("make:middleware", args)
	if !ok {
		return code
	}
	pascal, snake, ok := scaffoldNames("make:middleware", raw)
	if !ok {
		return 2
	}
	funcName := pascal
	if !strings.HasSuffix(funcName, "Middleware") {
		funcName += "Middleware"
	}
	tpl := `package middleware

import "github.com/momochong0/webmango/go/webman"

// __FUNC__ 返回 __SNAKE__ 中间件；在路由上通过 webman 路由参数或路由组注册。
func __FUNC__() webman.Middleware {
	return func(next webman.Handler) webman.Handler {
		return func(c *webman.Context) error {
			// TODO：在调用下一个处理器前执行校验/注入逻辑
			return next(c)
		}
	}
}
`
	content := fillTemplate(tpl, "__FUNC__", funcName, "__SNAKE__", snake)
	return writeScaffold(base, "middleware/"+snake+".go", content, force)
}
