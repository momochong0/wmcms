package validation_test

import (
	"strings"
	"testing"

	"github.com/momochong0/wmcms/validation"
)

func TestWithRuleReceivesContext(t *testing.T) {
	var seen validation.RuleContext
	v := validation.Make(
		map[string]any{"cover": "/media/a.png", "other": "x"},
		validation.Rules{"cover": "media_url:one,two"},
		validation.Labels(map[string]string{"cover": "封面图"}),
		validation.Messages(map[string]string{"cover.media_url": "封面图不合规"}),
		validation.WithRule("media_url", func(ctx validation.RuleContext) string {
			seen = ctx
			if ctx.Value == "/media/b.png" {
				return "封面图不合规"
			}
			return ""
		}),
	)
	if v.Fails() {
		t.Fatalf("自定义规则应通过: %#v", v.Errors())
	}
	if seen.Field != "cover" || seen.Attribute != "封面图" || seen.Value != "/media/a.png" || seen.Empty {
		t.Fatalf("RuleContext 字段异常: %#v", seen)
	}
	if len(seen.Params) != 2 || seen.Params[0] != "one" || seen.Params[1] != "two" {
		t.Fatalf("RuleContext.Params = %#v", seen.Params)
	}
	if seen.Data["other"] != "x" {
		t.Fatalf("RuleContext.Data = %#v", seen.Data)
	}

	// 命中自定义错误时，Messages 的「字段.规则」仍然生效。
	v2 := validation.Make(
		map[string]any{"cover": "/media/b.png"},
		validation.Rules{"cover": "media_url"},
		validation.Messages(map[string]string{"cover.media_url": "封面图不合规"}),
		validation.WithRule("media_url", func(ctx validation.RuleContext) string {
			if ctx.Value == "/media/b.png" {
				return "自定义规则失败"
			}
			return ""
		}),
	)
	if got := v2.First("cover"); got != "封面图不合规" {
		t.Fatalf("自定义规则错误文案 = %q", got)
	}
}

func TestExtendAndLocalOverride(t *testing.T) {
	const ruleName = "test_even_number"
	validation.Extend(ruleName, func(ctx validation.RuleContext) string {
		n, ok := ctx.Value.(int)
		if !ok || n%2 != 0 {
			return ctx.Attribute + " 必须是偶数"
		}
		return ""
	})

	v := validation.Make(map[string]any{"n": 3}, validation.Rules{"n": ruleName}, validation.Labels(map[string]string{"n": "数量"}))
	if got := v.First("n"); got != "数量 必须是偶数" {
		t.Fatalf("全局规则错误 = %q", got)
	}

	// 当前校验器的 WithRule 优先于全局规则，且不影响其他校验器。
	v2 := validation.Make(
		map[string]any{"n": 3},
		validation.Rules{"n": ruleName},
		validation.WithRule(ruleName, func(ctx validation.RuleContext) string {
			return "局部规则命中"
		}),
	)
	if got := v2.First("n"); got != "局部规则命中" {
		t.Fatalf("局部规则错误 = %q", got)
	}
	v3 := validation.Make(map[string]any{"n": 3}, validation.Rules{"n": ruleName})
	if got := v3.First("n"); got != "n 必须是偶数" {
		t.Fatalf("局部规则不应污染全局规则: %q", got)
	}

	// 空名称与 nil 实现被忽略，不会注册出异常规则。
	validation.Extend("", func(validation.RuleContext) string { return "never" })
	validation.Extend("ignored_rule", nil)
	v4 := validation.Make(map[string]any{"x": "y"}, validation.Rules{"x": "ignored_rule"})
	if got := v4.First("x"); !strings.Contains(got, "未知的校验规则") {
		t.Fatalf("nil 规则不应被注册: %q", got)
	}
}

func TestSometimesAndNullableModifiers(t *testing.T) {
	// sometimes：字段完全缺失时跳过 required。
	v := validation.Make(map[string]any{}, validation.Rules{"nickname": "sometimes|required|string|max:10"})
	if v.Fails() {
		t.Fatalf("sometimes 缺失字段应跳过: %#v", v.Errors())
	}
	// 字段存在但为空时仍执行 required。
	v2 := validation.Make(map[string]any{"nickname": "  "}, validation.Rules{"nickname": "sometimes|required"})
	if !v2.Fails() {
		t.Fatal("sometimes 字段存在但为空时应触发 required")
	}

	// nullable：空值跳过后续非 required 规则。
	v3 := validation.Make(map[string]any{"email": ""}, validation.Rules{"email": "nullable|email"})
	if v3.Fails() {
		t.Fatalf("nullable 空值应通过: %#v", v3.Errors())
	}
	// nullable + required：required 仍然拦截空值。
	v4 := validation.Make(map[string]any{"email": ""}, validation.Rules{"email": "nullable|required|email"})
	if v4.Passes() {
		t.Fatal("nullable + required 空值应失败")
	}
	// nullable 仅对空值生效，非空值继续执行后续规则。
	v5 := validation.Make(map[string]any{"email": "bad"}, validation.Rules{"email": "nullable|email"})
	if v5.Passes() {
		t.Fatal("nullable 非空值仍应校验邮箱")
	}
}
