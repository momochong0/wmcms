package validation

import (
	"context"
	"errors"
)

// ErrUnauthorized 表示表单授权检查未通过（对应 Laravel FormRequest::authorize 返回 false）。
var ErrUnauthorized = errors.New("validation: 无权提交该表单")

// Form 是可声明校验规则的表单/请求对象，对应 Laravel 的 FormRequest。
// 实现方只需提供 Rules；Messages、Labels 与 Authorize 为可选能力，通过可选接口声明。
type Form interface {
	Rules() Rules
}

// FormWithMessages 声明自定义错误文案。
type FormWithMessages interface {
	Messages() map[string]string
}

// FormWithLabels 声明字段中文名称。
type FormWithLabels interface {
	Labels() map[string]string
}

// FormWithData 为自带输入数据的表单提供数据源（对应 FormRequest 绑定请求输入）。
// NewRequest 收到 nil data 且表单实现该接口时使用它。
type FormWithData interface {
	Data() map[string]any
}

// FormAuthorizer 声明表单授权逻辑；返回 false 时校验直接返回 ErrUnauthorized。
type FormAuthorizer interface {
	Authorize(ctx context.Context) bool
}

// Request 是校验通过后的表单请求，提供校验数据读取能力。
type Request struct {
	validator *Validator
	label     string
}

// NewRequest 校验表单数据：先执行授权检查，再合并表单自带的文案/标签与调用方选项。
// 返回的 error 为 ErrUnauthorized 或 Errors；校验通过时 Request 可读取已校验字段。
func NewRequest(ctx context.Context, form Form, data map[string]any, opts ...Option) (*Request, error) {
	if form == nil {
		return nil, errors.New("validation: 表单不能为空")
	}
	if auth, ok := form.(FormAuthorizer); ok && !auth.Authorize(ctx) {
		return nil, ErrUnauthorized
	}
	if data == nil {
		if input, ok := form.(FormWithData); ok {
			data = input.Data()
		}
	}
	all := make([]Option, 0, len(opts)+2)
	if lf, ok := form.(FormWithLabels); ok {
		all = append(all, Labels(lf.Labels()))
	}
	if mf, ok := form.(FormWithMessages); ok {
		all = append(all, Messages(mf.Messages()))
	}
	all = append(all, opts...)
	v := Make(data, form.Rules(), all...)
	req := &Request{validator: v, label: "form"}
	if v.Fails() {
		return req, v.Errors()
	}
	return req, nil
}

// Validator 返回底层校验器。
func (r *Request) Validator() *Validator {
	if r == nil {
		return nil
	}
	return r.validator
}

// Passes 表示请求校验通过。
func (r *Request) Passes() bool { return r != nil && r.validator != nil && r.validator.Passes() }

// Validated 返回通过校验的字段子集（对应 Laravel 的 validated()）。
// 未传 fields 时返回全部数据副本；只返回 rules 中声明过的字段。
func (r *Request) Validated(fields ...string) map[string]any {
	out := map[string]any{}
	if r == nil || r.validator == nil {
		return out
	}
	return r.validator.Validated(fields...)
}

// Errors 返回校验错误副本；校验通过时为空集合。
func (r *Request) Errors() Errors {
	if r == nil || r.validator == nil {
		return Errors{}
	}
	return r.validator.Errors()
}

// First 返回指定字段的第一条错误；没有时返回空串。
func (r *Request) First(field string) string {
	if r == nil || r.validator == nil {
		return ""
	}
	return r.validator.First(field)
}
