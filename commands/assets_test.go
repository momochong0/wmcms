package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momochong0/wmcms/assets"
)

func TestAssetsBuildCommandWithFlags(t *testing.T) {
	ctx := context.Background()
	base, out, errOut := isolateCmdEnv(t)
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	writeAssetTestFile(t, filepath.Join(src, "site.css"), "body{color:red}")
	writeAssetTestFile(t, filepath.Join(src, "nested", "admin.js"), "console.log(1)")
	outputDir := filepath.Join(tmp, "out")
	manifestPath := filepath.Join(outputDir, "manifest.json")

	code := DispatchRun(ctx, base, "assets:build",
		"--source", src,
		"--output", outputDir,
		"--manifest", manifestPath,
	)
	if code != 0 {
		t.Fatalf("assets:build 退出码 = %d, stderr=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"已构建 2 个前端资源", "资源清单：" + manifestPath, "版本 "} {
		if !strings.Contains(text, want) {
			t.Errorf("输出缺少 %q:\n%s", want, text)
		}
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("读取清单失败: %v", err)
	}
	var manifest assets.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("清单不是合法 JSON: %v", err)
	}
	if len(manifest) != 2 || manifest["site.css"].File == "" || manifest["nested/admin.js"].File == "" {
		t.Fatalf("清单内容异常: %#v", manifest)
	}
	for _, entry := range manifest {
		if _, err := os.Stat(filepath.Join(outputDir, filepath.FromSlash(entry.File))); err != nil {
			t.Errorf("构建文件不存在 %s: %v", entry.File, err)
		}
	}

	// 参数错误返回 2，源目录不存在返回 1。
	out.Reset()
	errOut.Reset()
	if code := DispatchRun(ctx, base, "assets:build", "--unknown"); code != 2 || !strings.Contains(errOut.String(), "参数错误") {
		t.Errorf("未知参数应返回 2: code=%d stderr=%q", code, errOut.String())
	}
	errOut.Reset()
	if code := DispatchRun(ctx, base, "assets:build", "--source", filepath.Join(tmp, "missing"), "--output", outputDir, "--manifest", manifestPath); code != 1 || !strings.Contains(errOut.String(), "构建前端资源失败") {
		t.Errorf("缺失源目录应返回 1: code=%d stderr=%q", code, errOut.String())
	}
}

func TestAssetsBuildCommandUsesFrontendConfig(t *testing.T) {
	ctx := context.Background()
	// 清空宿主环境中的 FRONTEND_*，确保使用临时目录下的 config/frontend.yaml。
	for _, key := range []string{
		"FRONTEND_SOURCE_DIR", "FRONTEND_OUTPUT_DIR", "FRONTEND_MANIFEST",
		"FRONTEND_BASE_URL", "FRONTEND_FALLBACK_URL", "FRONTEND_DEV_SERVER",
		"FRONTEND_VERSION", "FRONTEND_INERTIA", "FRONTEND_INERTIA_ROOT",
	} {
		t.Setenv(key, "")
	}
	base := t.TempDir()
	writeAssetTestFile(t, filepath.Join(base, "config", "frontend.yaml"), "source_dir: assets-src\noutput_dir: built\nmanifest: built/manifest.json\n")
	writeAssetTestFile(t, filepath.Join(base, "assets-src", "site.css"), "body{}")

	var outBuf, errBuf strings.Builder
	oldOut, oldErr := Output, ErrorOutput
	Output, ErrorOutput = &outBuf, &errBuf
	t.Cleanup(func() {
		Output, ErrorOutput = oldOut, oldErr
	})

	code := DispatchRun(ctx, base, "assets:build")
	if code != 0 {
		t.Fatalf("assets:build 退出码 = %d, stderr=%s", code, errBuf.String())
	}
	raw, err := os.ReadFile(filepath.Join(base, "built", "manifest.json"))
	if err != nil {
		t.Fatalf("未按 config/frontend.yaml 生成清单: %v; stderr=%s", err, errBuf.String())
	}
	var manifest assets.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("清单非法: %v", err)
	}
	if _, ok := manifest["assets-src/site.css"]; !ok || len(manifest) != 1 {
		t.Fatalf("清单条目异常: %#v", manifest)
	}
}

func writeAssetTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
