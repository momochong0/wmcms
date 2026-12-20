package assets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestResolverFallbackWithoutManifest(t *testing.T) {
	r := New(nil, Options{})
	if r.Version() != "" {
		t.Fatalf("无清单时版本应为空，得到 %q", r.Version())
	}
	if got := r.URL("site.css"); got != "/static/site.css" {
		t.Fatalf("URL(site.css) = %q", got)
	}
	if got := r.URL(""); got != "/static/" {
		t.Fatalf("URL(空) = %q", got)
	}
	if got := r.URL(`nested\admin.js`); got != "/static/admin.js" {
		t.Fatalf("反斜杠资源名 = %q", got)
	}
	if got := r.Styles("site.css", "site.css"); !reflect.DeepEqual(got, []string{"/static/site.css"}) {
		t.Fatalf("Styles = %#v", got)
	}
	if got := r.Scripts("admin.js", "admin.js"); !reflect.DeepEqual(got, []string{"/static/admin.js"}) {
		t.Fatalf("Scripts = %#v", got)
	}
	var nilResolver *Resolver
	if got := nilResolver.URL("admin.css"); got != "/static/admin.css" {
		t.Fatalf("nil Resolver URL = %q", got)
	}
	if got := nilResolver.Styles("admin.css"); !reflect.DeepEqual(got, []string{"/static/admin.css"}) {
		t.Fatalf("nil Resolver Styles = %#v", got)
	}
}

func TestResolverManifestLookupAndImports(t *testing.T) {
	manifest := Manifest{
		"resources/public/static/site.css": {
			File: "site-abc.css", Src: "resources/public/static/site.css", IsEntry: true,
		},
		"resources/public/static/admin.css": {
			File: "admin-def.css",
			CSS:  []string{"vendor.css", "admin-def.css"},
			Imports: []string{
				"resources/public/static/base.css",
			},
		},
		"resources/public/static/base.css": {
			File: "base-ghi.css",
			CSS:  []string{"base-ghi.css"},
		},
		"resources/public/static/admin.js": {File: "admin-jkl.js"},
	}
	r := New(manifest, Options{
		SourceDir:   "resources/public/static",
		BaseURL:     "/static/build/",
		FallbackURL: "/static/",
	})
	if got := r.URL("site.css"); got != "/static/build/site-abc.css" {
		t.Fatalf("URL(site.css) = %q", got)
	}
	if got := r.URL("resources/public/static/site.css"); got != "/static/build/site-abc.css" {
		t.Fatalf("按完整键查询 = %q", got)
	}
	if got := r.URL("missing.css"); got != "/static/missing.css" {
		t.Fatalf("未命中清单应回退: %q", got)
	}
	wantStyles := []string{"/static/build/base-ghi.css", "/static/build/vendor.css", "/static/build/admin-def.css"}
	if got := r.Styles("admin.css"); !reflect.DeepEqual(got, wantStyles) {
		t.Fatalf("Styles(admin.css) = %#v, want %#v", got, wantStyles)
	}
	if got := r.Styles("site.css", "admin.css"); len(got) != 4 || got[0] != "/static/build/site-abc.css" {
		t.Fatalf("Styles 合并去重异常: %#v", got)
	}
	if got := r.Scripts("admin.js", "admin.js"); !reflect.DeepEqual(got, []string{"/static/build/admin-jkl.js"}) {
		t.Fatalf("Scripts = %#v", got)
	}
}

func TestResolverRejectsUnsafeManifestPaths(t *testing.T) {
	manifest := Manifest{
		"a.css": {File: "../evil.css"},
		"b.css": {File: "https://evil.example/x.css"},
		"c.css": {File: "/absolute.css"},
		"d.css": {File: "ok/d.css"},
	}
	r := New(manifest, Options{BaseURL: "/static/build", FallbackURL: "/static"})
	for name, want := range map[string]string{
		"a.css": "/static/a.css",
		"b.css": "/static/b.css",
		"c.css": "/static/c.css",
		"d.css": "/static/build/ok/d.css",
	} {
		if got := r.URL(name); got != want {
			t.Errorf("URL(%s) = %q, want %q", name, got, want)
		}
	}
}

func TestResolverDevServer(t *testing.T) {
	manifest := Manifest{
		"resources/public/static/admin.js": {File: "admin-jkl.js", Src: "/resources/js/admin.js"},
	}
	r := New(manifest, Options{
		SourceDir:   "resources/public/static",
		DevServer:   "http://localhost:5173/",
		BaseURL:     "/static/build",
		FallbackURL: "/static",
	})
	if got := r.URL("admin.js"); got != "http://localhost:5173/resources/js/admin.js" {
		t.Fatalf("开发服务器 URL = %q", got)
	}
	if got := r.URL("site.css"); got != "http://localhost:5173/resources/public/static/site.css" {
		t.Fatalf("开发服务器回退 URL = %q", got)
	}
	if got := r.Styles("site.css"); !reflect.DeepEqual(got, []string{"http://localhost:5173/resources/public/static/site.css"}) {
		t.Fatalf("开发服务器 Styles = %#v", got)
	}
}

func TestLoadManifest(t *testing.T) {
	base := t.TempDir()
	manifestPath := filepath.Join(base, "build", "manifest.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{
	  "resources/public/static/site.css": {"file": "site-abc.css", "isEntry": true}
	}`)
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Load(Config{
		BasePath:     base,
		ManifestPath: "build/manifest.json",
		SourceDir:    "resources/public/static",
		BaseURL:      "/static/build",
		FallbackURL:  "/static",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if r.Version() == "" {
		t.Fatal("加载清单后应生成版本哈希")
	}
	if got := r.URL("site.css"); got != "/static/build/site-abc.css" {
		t.Fatalf("URL = %q", got)
	}

	// 清单不存在时返回回退解析器，不报错。
	missing, err := Load(Config{BasePath: base, ManifestPath: "build/missing.json"})
	if err != nil {
		t.Fatalf("缺失清单不应报错: %v", err)
	}
	if missing.Version() != "" || missing.URL("site.css") != "/static/site.css" {
		t.Fatalf("缺失清单应回退: version=%q url=%q", missing.Version(), missing.URL("site.css"))
	}

	// 非法清单返回错误。
	badPath := filepath.Join(base, "build", "bad.json")
	if err := os.WriteFile(badPath, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Config{BasePath: base, ManifestPath: "build/bad.json"}); err == nil {
		t.Fatal("非法清单应返回错误")
	}
}

func TestSafeRelative(t *testing.T) {
	cases := map[string]string{
		"a/b.css":      "a/b.css",
		`a\b.css`:      "a/b.css",
		"./a.css":      "a.css",
		"a/../b.css":   "b.css",
		"":             "",
		"../a.css":     "",
		"a/../../b":    "",
		"/a.css":       "",
		"http://a.css": "",
	}
	for input, want := range cases {
		got, ok := safeRelative(input)
		if want == "" {
			if ok {
				t.Errorf("safeRelative(%q) 应拒绝，得到 %q", input, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("safeRelative(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
}

func TestBuildAssetsAndManifest(t *testing.T) {
	base := t.TempDir()
	writeFile(t, filepath.Join(base, "src", "site.css"), "body{color:red}")
	writeFile(t, filepath.Join(base, "src", "nested", "admin.js"), "console.log('admin')")

	res, err := Build(BuildOptions{
		BasePath:     base,
		SourceDir:    "src",
		OutputDir:    "out",
		ManifestPath: "out/manifest.json",
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(res.Files) != 2 || res.Version == "" {
		t.Fatalf("构建结果异常: %+v", res)
	}
	for _, file := range res.Files {
		if _, err := os.Stat(filepath.Join(base, "out", filepath.FromSlash(file))); err != nil {
			t.Errorf("构建输出不存在 %s: %v", file, err)
		}
	}
	var manifest Manifest
	raw, err := os.ReadFile(filepath.Join(base, "out", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("清单不是合法 JSON: %v", err)
	}
	if len(manifest) != 2 {
		t.Fatalf("清单条目 = %#v", manifest)
	}
	entry, ok := manifest["src/site.css"]
	if !ok || !strings.HasPrefix(entry.File, "site-") || !strings.HasSuffix(entry.File, ".css") {
		t.Fatalf("site.css 清单条目 = %#v", entry)
	}

	// 构建结果可直接交给 Load 解析。
	r, err := Load(Config{
		BasePath:     base,
		ManifestPath: "out/manifest.json",
		BaseURL:      "/static/build",
		FallbackURL:  "/static",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if r.Version() != res.Version {
		t.Fatalf("Load 版本 %q != Build 版本 %q", r.Version(), res.Version)
	}
	if got := r.URL("site.css"); got != "/static/build/"+entry.File {
		t.Fatalf("URL(site.css) = %q", got)
	}

	// 重复构建保持幂等。
	res2, err := Build(BuildOptions{
		BasePath:     base,
		SourceDir:    "src",
		OutputDir:    "out",
		ManifestPath: "out/manifest.json",
	})
	if err != nil {
		t.Fatalf("第二次 Build: %v", err)
	}
	if res2.Version != res.Version || !reflect.DeepEqual(res2.Files, res.Files) {
		t.Fatalf("重复构建结果不一致: %+v vs %+v", res, res2)
	}

	// 修改源文件后，旧哈希文件应被清理。
	oldFile := filepath.Join(base, "out", filepath.FromSlash(entry.File))
	writeFile(t, filepath.Join(base, "src", "site.css"), "body{color:blue}")
	res3, err := Build(BuildOptions{
		BasePath:     base,
		SourceDir:    "src",
		OutputDir:    "out",
		ManifestPath: "out/manifest.json",
	})
	if err != nil {
		t.Fatalf("第三次 Build: %v", err)
	}
	if res3.Version == res.Version {
		t.Fatal("源文件内容变化后清单版本应变化")
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("旧哈希文件未被清理: %v", err)
	}
}

func TestBuildSkipsOutputDirAndRemovesDeletedFiles(t *testing.T) {
	base := t.TempDir()
	writeFile(t, filepath.Join(base, "public", "site.css"), "body{}")
	opts := BuildOptions{
		BasePath:     base,
		SourceDir:    "public",
		OutputDir:    "public/build",
		ManifestPath: "public/build/manifest.json",
	}
	res, err := Build(opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(res.Manifest) != 1 {
		t.Fatalf("输出目录不应被扫描进清单: %#v", res.Manifest)
	}
	// 第二次构建仍只应包含一个源文件（不递归包含 build 目录）。
	res2, err := Build(opts)
	if err != nil {
		t.Fatalf("第二次 Build: %v", err)
	}
	if len(res2.Manifest) != 1 {
		t.Fatalf("第二次构建清单 = %#v", res2.Manifest)
	}

	// 删除源文件后重新构建，旧输出应被清理。
	oldOutput := filepath.Join(base, "public", "build", filepath.FromSlash(res.Files[0]))
	if err := os.Remove(filepath.Join(base, "public", "site.css")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(base, "public", "other.css"), "p{}")
	res3, err := Build(opts)
	if err != nil {
		t.Fatalf("第三次 Build: %v", err)
	}
	if len(res3.Manifest) != 1 {
		t.Fatalf("删除源文件后清单 = %#v", res3.Manifest)
	}
	if _, err := os.Stat(oldOutput); !os.IsNotExist(err) {
		t.Errorf("已删除源文件对应的旧输出未清理: %v", err)
	}
}

func TestBuildErrors(t *testing.T) {
	base := t.TempDir()
	if _, err := Build(BuildOptions{BasePath: base, SourceDir: "missing"}); err == nil {
		t.Fatal("缺失源目录应返回错误")
	}
	if err := os.MkdirAll(filepath.Join(base, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(BuildOptions{BasePath: base, SourceDir: "empty"}); err == nil || !strings.Contains(err.Error(), "没有可构建的文件") {
		t.Fatalf("空源目录错误 = %v", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
