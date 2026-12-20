package validation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/momochong0/wmcms/validation"
)

// profileForm 覆盖 Form 的全部可选能力：规则、文案、标签、数据与授权。
type profileForm struct {
	data        map[string]any
	authorized  bool
	authorizeBy bool
}

func (f *profileForm) Rules() validation.Rules {
	return validation.Rules{
		"name":  "required|string|max:20",
		"email": "required|email",
	}
}

func (f *profileForm) Messages() map[string]string {
	return map[string]string{
		"name.required": "请填写姓名",
		"email.email":   "邮箱看起来不对",
	}
}

func (f *profileForm) Labels() map[string]string {
	return map[string]string{"name": "姓名", "email": "联系邮箱"}
}

func (f *profileForm) Data() map[string]any {
	return f.data
}

func (f *profileForm) Authorize(ctx context.Context) bool {
	_ = ctx
	if f.authorizeBy {
		return f.authorized
	}
	return true
}

func TestNewRequestAuthorization(t *testing.T) {
	form := &profileForm{
		data:        map[string]any{"name": "张三", "email": "zhang@example.com"},
		authorized:  false,
		authorizeBy: true,
	}
	req, err := validation.NewRequest(context.Background(), form, nil)
	if req != nil {
		t.Fatalf("授权失败时不应返回请求: %#v", req)
	}
	if !errors.Is(err, validation.ErrUnauthorized) {
		t.Fatalf("授权失败错误 = %v", err)
	}
}

func TestNewRequestUsesFormDataAndMessages(t *testing.T) {
	form := &profileForm{
		data:        map[string]any{"name": "", "email": "not-an-email", "extra": "ignored"},
		authorizeBy: false,
	}
	req, err := validation.NewRequest(context.Background(), form, nil)
	if err == nil {
		t.Fatal("空姓名与非法邮箱应校验失败")
	}
	var verrs validation.Errors
	if !errors.As(err, &verrs) {
		t.Fatalf("错误类型 = %T，应为 validation.Errors", err)
	}
	if verrs["name"] != "请填写姓名" || verrs["email"] != "邮箱看起来不对" {
		t.Fatalf("表单自定义文案未生效: %#v", verrs)
	}
	if req == nil || req.Passes() {
		t.Fatal("失败时应返回带错误的请求")
	}
	if req.First("name") != "请填写姓名" {
		t.Fatalf("Request.First = %q", req.First("name"))
	}
	if got := req.Errors(); got["email"] != "邮箱看起来不对" {
		t.Fatalf("Request.Errors = %#v", got)
	}
}

func TestNewRequestValidated(t *testing.T) {
	form := &profileForm{
		data: map[string]any{
			"name":  "李四",
			"email": "li@example.com",
			"extra": "保留但未声明规则",
		},
		authorizeBy: false,
	}
	req, err := validation.NewRequest(context.Background(), form, nil)
	if err != nil {
		t.Fatalf("校验应通过: %v", err)
	}
	if !req.Passes() || req.Validator() == nil {
		t.Fatal("通过校验的请求应可访问校验器")
	}
	all := req.Validated()
	if len(all) != 2 || all["name"] != "李四" || all["email"] != "li@example.com" {
		t.Fatalf("Validated() 应只包含声明规则的字段: %#v", all)
	}
	if _, ok := all["extra"]; ok {
		t.Fatal("Validated() 不应包含未声明规则的字段")
	}
	one := req.Validated("name", "extra")
	if len(one) != 1 || one["name"] != "李四" {
		t.Fatalf("按字段读取 Validated() = %#v", one)
	}
	// 返回值是副本，修改不应影响底层数据。
	one["name"] = "王五"
	if req.Validated()["name"] != "李四" {
		t.Fatal("Validated() 应返回独立副本")
	}
}

func TestNewRequestCallerOptionsOverrideForm(t *testing.T) {
	form := &profileForm{
		data:        map[string]any{"name": "", "email": "bad"},
		authorizeBy: false,
	}
	_, err := validation.NewRequest(
		context.Background(),
		form,
		map[string]any{"name": "", "email": "bad"},
		validation.Labels(map[string]string{"name": "昵称"}),
		validation.Messages(map[string]string{"name.required": "请填写昵称"}),
	)
	var verrs validation.Errors
	if !errors.As(err, &verrs) {
		t.Fatalf("错误类型 = %T", err)
	}
	if verrs["name"] != "请填写昵称" {
		t.Fatalf("调用方文案应覆盖表单文案: %#v", verrs)
	}
}

func TestNewRequestRejectsNilForm(t *testing.T) {
	if _, err := validation.NewRequest(context.Background(), nil, nil); err == nil {
		t.Fatal("nil 表单应返回错误")
	}
}
