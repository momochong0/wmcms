package services

import (
	"errors"
	"strings"
	"testing"
)

func TestValidatePasswordMessages(t *testing.T) {
	cases := []struct {
		password string
		want     string
	}{
		{"", "密码至少需要 8 位"},
		{"1234567", "密码至少需要 8 位"},
		{"12345678", ""},
		{strings.Repeat("a", 128), ""},
		{strings.Repeat("a", 129), "密码长度不能超过 128 位"},
	}
	for _, tc := range cases {
		if got := validatePassword(tc.password); got != tc.want {
			t.Errorf("validatePassword(%q) = %q, want %q", tc.password, got, tc.want)
		}
	}
}

func TestValidateSettingNumericBoundaries(t *testing.T) {
	cases := []struct {
		key   string
		value string
		want  string
	}{
		{"posts_per_page", "1", ""},
		{"posts_per_page", "50", ""},
		{"posts_per_page", "0", "每页文章数必须是 1–50 之间的整数"},
		{"posts_per_page", "999", "每页文章数必须是 1–50 之间的整数"},
		{"posts_per_page", "many", "每页文章数必须是 1–50 之间的整数"},
		{"posts_per_page", "", "每页文章数必须是 1–50 之间的整数"},
		{"site_title", "  ", "站点标题不能为空"},
		{"contact_email", "", ""},
		{"contact_email", "not-an-email", "联系邮箱格式不正确"},
	}
	for _, tc := range cases {
		if got := validateSetting(tc.key, tc.value); got != tc.want {
			t.Errorf("validateSetting(%q, %q) = %q, want %q", tc.key, tc.value, got, tc.want)
		}
	}
}

func TestValidationErrorsAlias(t *testing.T) {
	var err error = ValidationErrors{"password": "密码至少需要 8 位"}
	var target ValidationErrors
	if !errors.As(err, &target) {
		t.Fatal("errors.As 应能提取 ValidationErrors")
	}
	if target["password"] != "密码至少需要 8 位" {
		t.Fatalf("提取结果 = %#v", target)
	}
}
