package validation_test

import (
	"strings"
	"testing"

	"github.com/momochong0/wmcms/validation"
)

func TestRequiredAndBasicRules(t *testing.T) {
	v := validation.Make(map[string]any{
		"name":  "  ",
		"email": "not-an-email",
		"age":   "abc",
		"site":  "ftp://example.com",
		"role":  "guest",
		"ok":    "maybe",
		"when":  "2026-13-40",
	}, validation.Rules{
		"name":  "required|string|min:2|max:5",
		"email": "required|email",
		"age":   "required|integer",
		"site":  "url",
		"role":  "in:admin,editor",
		"ok":    "boolean",
		"when":  "date",
		"none":  "required",
	})
	if v.Passes() {
		t.Fatal("应存在校验错误")
	}
	errs := v.Errors()
	for _, field := range []string{"name", "email", "age", "site", "role", "ok", "when", "none"} {
		if errs[field] == "" {
			t.Errorf("字段 %s 应有错误，实际没有", field)
		}
	}
	if !strings.Contains(errs["name"], "不能为空") {
		t.Errorf("空白字符串应视为空: %q", errs["name"])
	}
	if v.First("email") == "" || v.Error() == "" {
		t.Error("First/Error 不应为空")
	}
}

func TestValidDataPasses(t *testing.T) {
	data := map[string]any{
		"title":                 "Hello World",
		"email":                 "user@example.com",
		"password":              "secret123",
		"password_confirmation": "secret123",
		"role":                  "admin",
		"age":                   30,
		"score":                 "3.14",
		"active":                "true",
		"url":                   "https://example.com/a?b=1",
		"date":                  "2026-12-20",
		"at":                    "2026-12-20T10:30",
		"slug":                  "hello-world-2",
		"dash":                  "abc_DEF-123",
		"json":                  `{"a":1}`,
		"code":                  "AB-123",
		"start":                 "https://example.com",
		"arr":                   []string{"a", "b"},
		"nick":                  "bob",
		"other":                 "alice",
	}
	v := validation.Make(data, validation.Rules{
		"title":    "required|string|between:5,20",
		"email":    "required|email|max:120",
		"password": "required|string|min:8|confirmed",
		"role":     "required|in:admin,editor",
		"age":      "required|integer|min:18|max:60",
		"score":    "numeric|between:1,10",
		"active":   "boolean",
		"url":      "url",
		"date":     "date",
		"at":       "datetime",
		"slug":     "slug|max:80",
		"dash":     "alpha_dash",
		"json":     "json",
		"code":     "regex:^[A-Z]{2}-\\d{3}$",
		"start":    "starts_with:https://",
		"arr":      "array",
		"nick":     "different:other|same:nick",
		"nulled":   "nullable|email",
		"empty":    "email|min:5",
	})
	if v.Fails() {
		t.Fatalf("全部数据应通过校验: %v", v.Errors())
	}
	v2 := validation.Make(map[string]any{"url": "https://example.com/x"}, validation.Rules{"url": "ends_with:/x"})
	if v2.Fails() {
		t.Fatalf("ends_with 应通过: %v", v2.Errors())
	}
}

func TestFailureRules(t *testing.T) {
	cases := []struct {
		name  string
		field string
		value any
		rule  string
	}{
		{"string", "f", 123, "string"},
		{"integer", "f", "1.5", "integer"},
		{"numeric", "f", "abc", "numeric"},
		{"boolean", "f", "maybe", "boolean"},
		{"email", "f", "bad", "email"},
		{"url", "f", "not a url", "url"},
		{"min string", "f", "abc", "min:5"},
		{"max string", "f", "abcdef", "max:3"},
		{"min numeric", "f", 5, "min:10"},
		{"max numeric", "f", 100, "max:10"},
		{"between", "f", "abcdef", "between:1,3"},
		{"in", "f", "x", "in:a,b"},
		{"not_in", "f", "a", "not_in:a,b"},
		{"confirmed", "f", "a", "confirmed"},
		{"same", "f", "a", "same:other"},
		{"different", "f", "b", "different:other"},
		{"date", "f", "2026-02-30x", "date"},
		{"datetime", "f", "yesterday", "datetime"},
		{"slug", "f", "Hello World", "slug"},
		{"alpha_dash", "f", "a b", "alpha_dash"},
		{"json", "f", "{bad", "json"},
		{"regex", "f", "abc", "regex:^\\d+$"},
		{"starts_with", "f", "abc", "starts_with:x,y"},
		{"ends_with", "f", "abc", "ends_with:x,y"},
		{"array", "f", "a", "array"},
		{"unknown", "f", "a", "no_such_rule"},
		{"bad min", "f", "a", "min:abc"},
		{"bad between", "f", "a", "between:1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := validation.Make(map[string]any{tc.field: tc.value, "other": "b", "f_confirmation": "c"}, validation.Rules{tc.field: tc.rule})
			if v.Passes() {
				t.Fatalf("规则 %q 对值 %#v 应失败", tc.rule, tc.value)
			}
		})
	}
}

func TestOptionalAndNullable(t *testing.T) {
	// 非 required 规则对空值跳过。
	v := validation.Make(map[string]any{"email": "", "name": nil}, validation.Rules{"email": "email|min:5", "name": "string|max:10"})
	if v.Fails() {
		t.Fatalf("空值应跳过非 required 规则: %v", v.Errors())
	}
	// nullable + required：required 仍然拦截空值。
	v2 := validation.Make(map[string]any{"x": ""}, validation.Rules{"x": "nullable|required|email"})
	if v2.Passes() {
		t.Fatal("nullable 后出现 required 时仍应校验必填")
	}
	if v2.First("x") == "" {
		t.Fatal("应产生必填错误")
	}
}

func TestCustomLabelsAndMessages(t *testing.T) {
	v := validation.Make(
		map[string]any{"email": "bad", "name": ""},
		validation.Rules{"email": "required|email", "name": "required"},
		validation.Labels(map[string]string{"email": "联系邮箱", "name": "名称"}),
		validation.Messages(map[string]string{
			"email.email": "联系邮箱看起来不对",
			"name":        "请填写名称",
		}),
	)
	if got := v.First("email"); got != "联系邮箱看起来不对" {
		t.Errorf("自定义字段.规则文案 = %q", got)
	}
	if got := v.First("name"); got != "请填写名称" {
		t.Errorf("自定义字段文案 = %q", got)
	}

	v2 := validation.Make(map[string]any{"email": "bad"}, validation.Rules{"email": "email"}, validation.Labels(map[string]string{"email": "联系邮箱"}))
	if got := v2.First("email"); !strings.Contains(got, "联系邮箱") {
		t.Errorf("默认文案应使用标签: %q", got)
	}
}

func TestErrorStringAndConvenience(t *testing.T) {
	v := validation.Make(validation.StringData(map[string]string{
		"b": "",
		"a": "",
	}), validation.Rules{"b": "required", "a": "required"})
	errStr := v.Error()
	if !strings.HasPrefix(errStr, "a: ") || !strings.Contains(errStr, "; b: ") {
		t.Errorf("Error() 应按字段排序: %q", errStr)
	}
	if v.Validate() {
		t.Error("重新校验仍应失败")
	}
	if !v.Fails() || v.Passes() {
		t.Error("Fails/Passes 不一致")
	}
}

func TestNumericZeroIsNotEmpty(t *testing.T) {
	v := validation.Make(map[string]any{"n": 0, "s": "0"}, validation.Rules{"n": "required|integer|min:0", "s": "required|string|min:1"})
	if v.Fails() {
		t.Fatalf("数字 0 / 字符串 \"0\" 不应被视为空: %v", v.Errors())
	}
}
