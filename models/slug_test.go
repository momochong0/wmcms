package models

import (
	"strings"
	"testing"
	"time"
)

func TestSlugify(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hello World", "hello-world"},
		{"  Go 1.27 & SQLite  ", "go-1-27-sqlite"},
		{"---already--dashed---", "already-dashed"},
		{"wmcms_architecture/v2", "wmcms-architecture-v2"},
		{"纯中文标题", ""},
		{"", ""},
		{"Ünicode Café", "nicode-caf"},
	}
	for _, tc := range cases {
		if got := Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	long := strings.Repeat("a", 100)
	if got := Slugify(long); len(got) != 80 {
		t.Errorf("长 slug 应截断为 80 个字符，得到 %d", len(got))
	}
	if got := Slugify(strings.Repeat("a", 79) + " b"); strings.HasSuffix(got, "-") || len(got) > 80 {
		t.Errorf("截断后不应以连字符结尾: %q", got)
	}
}

func TestHashSlugStable(t *testing.T) {
	a := HashSlug("article", "中文标题")
	b := HashSlug("article", "中文标题")
	if a != b {
		t.Fatalf("HashSlug 不稳定: %q != %q", a, b)
	}
	if !strings.HasPrefix(a, "article-") || len(a) != len("article-")+8 {
		t.Fatalf("HashSlug 格式不符合预期: %q", a)
	}
	if c := HashSlug("article", "另一个标题"); c == a {
		t.Fatalf("不同输入不应得到相同 slug: %q", c)
	}
}

func TestStatusHelpers(t *testing.T) {
	for _, s := range ArticleStatuses {
		if !ValidArticleStatus(s) {
			t.Errorf("ValidArticleStatus(%q) = false", s)
		}
		if StatusLabel(s) == "" || StatusLabel(s) == s {
			t.Errorf("StatusLabel(%q) 应返回中文标签", s)
		}
	}
	if ValidArticleStatus("unknown") {
		t.Error("非法文章状态不应通过校验")
	}
	if StatusLabel("unknown") != "unknown" {
		t.Errorf("未知状态应原样返回，得到 %q", StatusLabel("unknown"))
	}
	for _, s := range PageStatuses {
		if !ValidPageStatus(s) {
			t.Errorf("ValidPageStatus(%q) = false", s)
		}
	}
	for _, r := range UserRoles {
		if !ValidRole(r) || RoleLabel(r) == "" {
			t.Errorf("角色 %q 校验或标签失败", r)
		}
	}
	if ValidRole("root") {
		t.Error("非法角色不应通过校验")
	}
}

func TestPublishedTime(t *testing.T) {
	if got := (Article{}).PublishedTime(); !got.IsZero() {
		t.Errorf("零值 PublishedAt 的 PublishedTime 应为零值时间，得到 %v", got)
	}
	now := time.Now()
	a := Article{PublishedAt: &now}
	if got := a.PublishedTime(); !got.Equal(now) {
		t.Errorf("PublishedTime = %v, want %v", got, now)
	}
}

func TestMediaHelpers(t *testing.T) {
	m := Media{Filename: "abc.jpg", Size: 2048}
	if got := m.URL(); got != "/media/abc.jpg" {
		t.Errorf("URL() = %q", got)
	}
	if got := m.SizeKB(); got != "2.0 KB" {
		t.Errorf("SizeKB() = %q", got)
	}
}
