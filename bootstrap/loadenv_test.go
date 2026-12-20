package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvParsesAndDoesNotOverride(t *testing.T) {
	t.Setenv("WMCMS_TEST_EXISTING", "keep-me")
	_ = os.Unsetenv("WMCMS_TEST_PLAIN")
	_ = os.Unsetenv("WMCMS_TEST_DOUBLE")
	_ = os.Unsetenv("WMCMS_TEST_SINGLE")
	_ = os.Unsetenv("WMCMS_TEST_EXPORT")
	_ = os.Unsetenv("WMCMS_TEST_HASH")
	_ = os.Unsetenv("WMCMS_TEST_EMPTY")
	_ = os.Unsetenv("WMCMS_TEST_QUOTED_HASH")
	t.Cleanup(func() {
		for _, k := range []string{
			"WMCMS_TEST_EXISTING", "WMCMS_TEST_PLAIN", "WMCMS_TEST_DOUBLE", "WMCMS_TEST_SINGLE",
			"WMCMS_TEST_EXPORT", "WMCMS_TEST_HASH", "WMCMS_TEST_EMPTY", "WMCMS_TEST_QUOTED_HASH",
		} {
			_ = os.Unsetenv(k)
		}
	})

	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "\ufeff# 注释行\r\n" +
		"WMCMS_TEST_PLAIN=hello world  # 行尾注释\r\n" +
		"WMCMS_TEST_EXISTING=from-file\r\n" +
		"export WMCMS_TEST_EXPORT=exported\r\n" +
		"WMCMS_TEST_DOUBLE=\"line\\n\\\"quoted\\\"\" # 注释\r\n" +
		"WMCMS_TEST_SINGLE='raw # not comment'\r\n" +
		"WMCMS_TEST_HASH=a#b\r\n" +
		"WMCMS_TEST_QUOTED_HASH=\"x # y\"\r\n" +
		"WMCMS_TEST_EMPTY=\r\n" +
		"1INVALID=ignored\r\n" +
		"NO_EQUALS_LINE\r\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := LoadEnv(path); err != nil {
		t.Fatalf("LoadEnv: %v", err)
	}

	cases := map[string]string{
		"WMCMS_TEST_PLAIN":       "hello world",
		"WMCMS_TEST_EXISTING":    "keep-me",
		"WMCMS_TEST_EXPORT":      "exported",
		"WMCMS_TEST_DOUBLE":      "line\n\"quoted\"",
		"WMCMS_TEST_SINGLE":      "raw # not comment",
		"WMCMS_TEST_HASH":        "a#b",
		"WMCMS_TEST_QUOTED_HASH": "x # y",
		"WMCMS_TEST_EMPTY":       "",
	}
	for k, want := range cases {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if _, ok := os.LookupEnv("1INVALID"); ok {
		t.Error("非法键名不应写入环境变量")
	}
}

func TestLoadEnvMissingFileIsNil(t *testing.T) {
	if err := LoadEnv(filepath.Join(t.TempDir(), "not-exists.env")); err != nil {
		t.Fatalf("文件不存在时应返回 nil，得到: %v", err)
	}
}

func TestParseEnvValue(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"  abc  ", "abc"},
		{"abc # comment", "abc"},
		{"\"a b\"", "a b"},
		{"'a b'", "a b"},
		{"\"unterminated", "unterminated"},
		{"'unterminated", "unterminated"},
		{"a\"b", "a\"b"},
	}
	for _, tc := range cases {
		if got := parseEnvValue(tc.in); got != tc.want {
			t.Errorf("parseEnvValue(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBasePathFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WMCMS_BASE_PATH", dir)
	got := BasePath()
	want, _ := filepath.Abs(dir)
	if got != want {
		t.Fatalf("BasePath() = %q, want %q", got, want)
	}
}
