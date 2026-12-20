package wmcms

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/commands"
)

// mockDelegate 捕获委托给 webmango CLI 的调用，避免 webman.Main 调用 os.Exit。
func mockDelegate(t *testing.T) (*int, *webman.Options) {
	t.Helper()
	calls := 0
	var got webman.Options
	old := delegateMain
	delegateMain = func(opts webman.Options) int {
		calls++
		got = opts
		return 7
	}
	t.Cleanup(func() { delegateMain = old })
	return &calls, &got
}

func TestDispatchHelp(t *testing.T) {
	calls, _ := mockDelegate(t)
	ctx := context.Background()
	for _, arg := range []string{"help", "--help", "-h"} {
		if code := Dispatch(ctx, webman.Options{Version: "1.0.0"}, []string{arg}); code != 0 {
			t.Errorf("Dispatch(%q) = %d, want 0", arg, code)
		}
	}
	if *calls != 0 {
		t.Errorf("help 不应委托给 webmango，实际调用 %d 次", *calls)
	}
}

func TestDispatchDelegatesFrameworkAndWorkerMode(t *testing.T) {
	ctx := context.Background()
	opts := webman.Options{Name: "wmcms", Version: "1.0.0", BasePath: t.TempDir()}

	cases := []struct {
		name string
		env  string
		args []string
	}{
		{"无参数", "", nil},
		{"start", "", []string{"start", "-d"}},
		{"stop", "", []string{"stop"}},
		{"route:list", "", []string{"route:list"}},
		{"未知命令", "", []string{"no-such-command"}},
		{"worker 角色环境变量", "http", []string{"__worker", "1"}},
		{"worker 角色 process", "process:queue", []string{"start"}},
		{"worker 子命令标记", "", []string{"__worker"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WEBMANGO_ROLE", "")
			if tc.env != "" {
				t.Setenv("WEBMANGO_ROLE", tc.env)
			}
			calls, got := mockDelegate(t)
			if code := Dispatch(ctx, opts, tc.args); code != 7 {
				t.Fatalf("Dispatch 应返回委托结果 7，得到 %d", code)
			}
			if *calls != 1 {
				t.Fatalf("应委托 1 次，实际 %d 次", *calls)
			}
			if got.Name != opts.Name || got.BasePath != opts.BasePath {
				t.Errorf("委托时 Options 不应被修改: %+v", *got)
			}
		})
	}
}

func TestDispatchInterceptsRegisteredCommand(t *testing.T) {
	t.Setenv("WEBMANGO_ROLE", "")
	calls, _ := mockDelegate(t)
	name := "test:echo"
	var gotBase string
	var gotArgs []string
	commands.Register(&commands.Command{
		Name:    name,
		Usage:   name + " ARG",
		Summary: "测试用命令",
		Run: func(_ context.Context, base string, args []string) int {
			gotBase = base
			gotArgs = args
			return 3
		},
	})

	dir := t.TempDir()
	code := Dispatch(context.Background(), webman.Options{Name: "wmcms", BasePath: dir}, []string{name, "a", "b"})
	if code != 3 {
		t.Fatalf("命中命令应返回其退出码 3，得到 %d", code)
	}
	if *calls != 0 {
		t.Errorf("命中自定义命令不应委托 webmango，实际 %d 次", *calls)
	}
	wantBase, _ := filepath.Abs(dir)
	if gotBase != wantBase {
		t.Errorf("命令收到的 base = %q, want 绝对路径 %q", gotBase, wantBase)
	}
	if strings.Join(gotArgs, "|") != "a|b" {
		t.Errorf("命令收到的 args = %v, want [a b]", gotArgs)
	}

	// 未注册的命令仍委托给 webmango
	if code := Dispatch(context.Background(), webman.Options{BasePath: dir}, []string{"other"}); code != 7 {
		t.Errorf("未知命令应委托，得到 %d", code)
	}
	if *calls != 1 {
		t.Errorf("未知命令应委托 1 次，实际 %d 次", *calls)
	}
}
