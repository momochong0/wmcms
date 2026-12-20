// Package validation 提供 Laravel 风格的声明式字段校验：
//
//	v := validation.Make(map[string]any{
//	    "email": "admin@example.com",
//	    "password": "secret123",
//	}, validation.Rules{
//	    "email":    "required|email",
//	    "password": "required|string|min:8",
//	})
//	if v.Fails() { ... v.Errors() ... }
//
// 规则用 | 分隔，参数用 : 传入（多个参数用逗号分隔），例如 "required|in:admin,editor"。
package validation

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Rules 是「字段 -> 规则串」映射。
type Rules map[string]string

// RuleContext 是自定义校验规则收到的上下文。
// 返回空串表示通过，返回非空文本表示该字段的校验错误。
type RuleContext struct {
	Field     string
	Attribute string
	Value     any
	Data      map[string]any
	Params    []string
	Empty     bool
}

// RuleFunc 是自定义规则实现。可通过 WithRule 挂到单个校验器，或用 Extend 注册为全局规则。
type RuleFunc func(ctx RuleContext) string

var (
	globalRulesMu sync.RWMutex
	globalRules   = map[string]RuleFunc{}
)

// Extend 注册全局自定义规则（同名会覆盖旧实现）；适合跨服务复用的业务规则。
func Extend(name string, fn RuleFunc) {
	name = strings.TrimSpace(name)
	if name == "" || fn == nil {
		return
	}
	globalRulesMu.Lock()
	globalRules[name] = fn
	globalRulesMu.Unlock()
}

func lookupGlobalRule(name string) (RuleFunc, bool) {
	globalRulesMu.RLock()
	fn, ok := globalRules[name]
	globalRulesMu.RUnlock()
	return fn, ok
}

// Option 配置校验器行为。
type Option func(*Validator)

// WithRule 为当前校验器注册（或覆盖）一条自定义规则。
func WithRule(name string, fn RuleFunc) Option {
	return func(v *Validator) {
		name = strings.TrimSpace(name)
		if name == "" || fn == nil {
			return
		}
		v.custom[name] = fn
	}
}

// Labels 自定义字段的中文名称（用于错误文案中的 :attribute）。
func Labels(labels map[string]string) Option {
	return func(v *Validator) {
		for k, val := range labels {
			v.labels[k] = val
		}
	}
}

// Messages 自定义错误文案。键为 "字段.规则" 或 "字段"。
// 可用占位符：:attribute、:min、:max、:values、:other、:value。
func Messages(messages map[string]string) Option {
	return func(v *Validator) {
		for k, val := range messages {
			v.messages[k] = val
		}
	}
}

// Validator 保存待校验数据、规则与产生的错误。
type Validator struct {
	data     map[string]any
	rules    Rules
	labels   map[string]string
	messages map[string]string
	errors   Errors
	custom   map[string]RuleFunc
}

// Make 创建校验器并立即执行校验。
func Make(data map[string]any, rules Rules, opts ...Option) *Validator {
	v := &Validator{
		data:     data,
		rules:    rules,
		labels:   map[string]string{},
		messages: map[string]string{},
		errors:   Errors{},
		custom:   map[string]RuleFunc{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(v)
		}
	}
	v.Validate()
	return v
}

// StringData 把常见的 map[string]string 表单数据转为 map[string]any。
func StringData(data map[string]string) map[string]any {
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = v
	}
	return out
}

// Validate 重新执行校验并返回是否通过。
func (v *Validator) Validate() bool {
	v.errors = Errors{}
	for field, ruleStr := range v.rules {
		value := v.data[field]
		v.validateField(field, value, ruleStr)
	}
	return len(v.errors) == 0
}

// Passes 表示校验通过。
func (v *Validator) Passes() bool { return len(v.errors) == 0 }

// Fails 表示存在校验错误。
func (v *Validator) Fails() bool { return len(v.errors) > 0 }

// Errors 返回字段级错误消息副本。
func (v *Validator) Errors() Errors {
	out := make(Errors, len(v.errors))
	for k, val := range v.errors {
		out[k] = val
	}
	return out
}

// First 返回字段的第一条错误；没有时返回空串。
func (v *Validator) First(field string) string { return v.errors[field] }

// Error 实现 error 接口（按字段名稳定排序拼接）。
func (v *Validator) Error() string { return v.errors.Error() }

// Data 返回原始校验数据副本。
func (v *Validator) Data() map[string]any {
	out := make(map[string]any, len(v.data))
	for k, val := range v.data {
		out[k] = val
	}
	return out
}

// Validated 返回通过校验的字段（对应 Laravel Validator::validated）。
// 未指定 fields 时返回全部规则字段；指定 fields 时仅返回其中声明过规则的字段。
func (v *Validator) Validated(fields ...string) map[string]any {
	out := map[string]any{}
	if len(fields) == 0 {
		for field := range v.rules {
			if val, ok := v.data[field]; ok {
				out[field] = val
			}
		}
		return out
	}
	for _, field := range fields {
		if _, declared := v.rules[field]; !declared {
			continue
		}
		if val, ok := v.data[field]; ok {
			out[field] = val
		}
	}
	return out
}

func (v *Validator) label(field string) string {
	if l := v.labels[field]; l != "" {
		return l
	}
	return field
}

func (v *Validator) addError(field, rule, msg string) {
	if _, exists := v.errors[field]; exists {
		return
	}
	// 自定义文案优先：字段.规则 -> 字段 -> 默认消息。
	if custom, ok := v.messages[field+"."+rule]; ok {
		v.errors[field] = custom
		return
	}
	if custom, ok := v.messages[field]; ok {
		v.errors[field] = custom
		return
	}
	v.errors[field] = msg
}

func (v *Validator) validateField(field string, value any, ruleStr string) {
	rules := strings.Split(ruleStr, "|")
	nullable, sometimes := false, false
	for _, r := range rules {
		switch strings.TrimSpace(r) {
		case "nullable":
			nullable = true
		case "sometimes":
			sometimes = true
		}
	}
	// sometimes：字段在数据中完全缺失时跳过整组规则（对应 Laravel 的 sometimes）。
	if sometimes {
		if _, present := v.data[field]; !present {
			return
		}
	}
	empty := isEmptyValue(value)
	if nullable && empty {
		hasRequired := false
		for _, r := range rules {
			if strings.TrimSpace(r) == "required" {
				hasRequired = true
				break
			}
		}
		if !hasRequired {
			return
		}
	}
	for _, raw := range rules {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "nullable" || raw == "sometimes" {
			// 规则串里显式写出的空段与修饰规则不参与校验。
			continue
		}
		name, params := parseRule(raw)
		// 非 required 规则对空值跳过（与 Laravel 一致）。
		if name != "required" && empty {
			continue
		}
		if msg := v.check(field, value, name, params, empty); msg != "" {
			v.addError(field, name, msg)
			return
		}
	}
}

func parseRule(raw string) (string, []string) {
	name, arg, has := strings.Cut(raw, ":")
	name = strings.TrimSpace(name)
	if !has {
		return name, nil
	}
	parts := strings.Split(arg, ",")
	return name, parts
}

func isEmptyValue(value any) bool {
	switch x := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []string:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

func asString(value any) string {
	switch x := value.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case fmt.Stringer:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

func asFloat(value any) (float64, bool) {
	switch x := value.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func (v *Validator) check(field string, value any, rule string, params []string, empty bool) string {
	attr := v.label(field)
	if fn, ok := v.custom[rule]; ok {
		return fn(RuleContext{Field: field, Attribute: attr, Value: value, Data: v.data, Params: params, Empty: empty})
	}
	if fn, ok := lookupGlobalRule(rule); ok {
		return fn(RuleContext{Field: field, Attribute: attr, Value: value, Data: v.data, Params: params, Empty: empty})
	}
	switch rule {
	case "required":
		if empty {
			return attr + " 不能为空"
		}
		return ""
	case "string":
		if _, ok := value.(string); !ok {
			return attr + " 必须是字符串"
		}
		return ""
	case "integer":
		if !isIntegerValue(value) {
			return attr + " 必须是整数"
		}
		return ""
	case "numeric":
		if _, ok := asFloat(value); !ok {
			return attr + " 必须是数字"
		}
		return ""
	case "boolean":
		if !isBooleanValue(value) {
			return attr + " 必须为布尔值"
		}
		return ""
	case "email":
		s := asString(value)
		if !isEmail(s) {
			return attr + " 邮箱格式不正确"
		}
		return ""
	case "url":
		if !isURL(asString(value)) {
			return attr + " 必须是合法的 URL"
		}
		return ""
	case "min":
		min, ok := paramInt(params, 0)
		if !ok {
			return attr + " 的 min 规则参数无效"
		}
		if sizeOf(value) < min {
			return fmt.Sprintf("%s 不能小于 %d", attr, min)
		}
		return ""
	case "max":
		max, ok := paramInt(params, 0)
		if !ok {
			return attr + " 的 max 规则参数无效"
		}
		if sizeOf(value) > max {
			return fmt.Sprintf("%s 不能大于 %d", attr, max)
		}
		return ""
	case "between":
		min, ok1 := paramInt(params, 0)
		max, ok2 := paramInt(params, 1)
		if !ok1 || !ok2 {
			return attr + " 的 between 规则参数无效"
		}
		n := sizeOf(value)
		if n < min || n > max {
			return fmt.Sprintf("%s 必须在 %d 到 %d 之间", attr, min, max)
		}
		return ""
	case "in":
		s := asString(value)
		for _, p := range params {
			if s == p {
				return ""
			}
		}
		return fmt.Sprintf("%s 必须是以下值之一：%s", attr, strings.Join(params, "、"))
	case "not_in":
		s := asString(value)
		for _, p := range params {
			if s == p {
				return fmt.Sprintf("%s 不能是 %s", attr, s)
			}
		}
		return ""
	case "confirmed":
		other, _ := v.data[field+"_confirmation"]
		if asString(value) != asString(other) {
			return attr + " 两次输入不一致"
		}
		return ""
	case "same":
		if len(params) == 0 {
			return attr + " 的 same 规则缺少字段名"
		}
		if asString(value) != asString(v.data[params[0]]) {
			return fmt.Sprintf("%s 必须与 %s 相同", attr, v.label(params[0]))
		}
		return ""
	case "different":
		if len(params) == 0 {
			return attr + " 的 different 规则缺少字段名"
		}
		if asString(value) == asString(v.data[params[0]]) {
			return fmt.Sprintf("%s 不能与 %s 相同", attr, v.label(params[0]))
		}
		return ""
	case "date":
		if !isDate(asString(value)) {
			return attr + " 必须是合法日期（YYYY-MM-DD）"
		}
		return ""
	case "datetime":
		if !isDateTime(asString(value)) {
			return attr + " 必须是合法的日期时间"
		}
		return ""
	case "slug":
		if !slugPattern.MatchString(asString(value)) {
			return attr + " 只能包含小写字母、数字与连字符"
		}
		return ""
	case "alpha_dash":
		if !alphaDashPattern.MatchString(asString(value)) {
			return attr + " 只能包含字母、数字、下划线与连字符"
		}
		return ""
	case "json":
		if !json.Valid([]byte(asString(value))) {
			return attr + " 必须是合法的 JSON"
		}
		return ""
	case "regex":
		pattern := ""
		if len(params) > 0 {
			pattern = strings.Join(params, ",")
		}
		// 支持在规则串中写成 regex:/^a.*$/ 形式。
		pattern = strings.TrimPrefix(pattern, "/")
		pattern = strings.TrimSuffix(pattern, "/")
		re, err := regexp.Compile(pattern)
		if err != nil {
			return attr + " 的 regex 规则无效"
		}
		if !re.MatchString(asString(value)) {
			return attr + " 格式不正确"
		}
		return ""
	case "starts_with":
		s := asString(value)
		for _, p := range params {
			if strings.HasPrefix(s, p) {
				return ""
			}
		}
		return fmt.Sprintf("%s 必须以 %s 开头", attr, strings.Join(params, "、"))
	case "ends_with":
		s := asString(value)
		for _, p := range params {
			if strings.HasSuffix(s, p) {
				return ""
			}
		}
		return fmt.Sprintf("%s 必须以 %s 结尾", attr, strings.Join(params, "、"))
	case "array":
		switch value.(type) {
		case []string, []any:
			return ""
		}
		return attr + " 必须是数组"
	default:
		return attr + " 使用了未知的校验规则 " + rule
	}
}

func paramInt(params []string, idx int) (int, bool) {
	if idx >= len(params) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(params[idx]))
	return n, err == nil
}

var (
	slugPattern      = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	alphaDashPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func sizeOf(value any) int {
	switch x := value.(type) {
	case string:
		return utf8.RuneCountInString(x)
	case []string:
		return len(x)
	case []any:
		return len(x)
	}
	if f, ok := asFloat(value); ok {
		if f < 0 {
			return 0
		}
		return int(f)
	}
	return utf8.RuneCountInString(asString(value))
}

func isIntegerValue(value any) bool {
	switch x := value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case string:
		_, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return err == nil
	}
	return false
}

func isBooleanValue(value any) bool {
	switch x := value.(type) {
	case bool:
		return true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "1", "0", "true", "false", "on", "off", "yes", "no":
			return true
		}
	}
	return false
}

func isEmail(email string) bool {
	email = strings.TrimSpace(email)
	if email == "" || len(email) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return false
	}
	return addr.Address == email && strings.Contains(email, "@")
}

func isURL(s string) bool {
	u, err := url.ParseRequestURI(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func isDate(s string) bool {
	_, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	return err == nil
}

var dateTimeLayouts = []string{
	time.RFC3339,
	"2006-01-02T15:04",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04:05",
}

func isDateTime(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, layout := range dateTimeLayouts {
		if _, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return true
		}
	}
	return false
}
