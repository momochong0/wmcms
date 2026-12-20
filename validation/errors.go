package validation

import (
	"sort"
	"strings"
)

// Errors 是统一的字段级错误集合（字段名 -> 提示信息），同时实现 error 接口。
// 业务服务层通过类型别名复用它，使校验器、服务与处理器共享同一种错误表示。
type Errors map[string]string

// Add 添加字段错误（同一字段只保留第一条）。
func (e Errors) Add(field, msg string) {
	if _, ok := e[field]; !ok {
		e[field] = msg
	}
}

// HasErrors 判断是否存在校验错误。
func (e Errors) HasErrors() bool { return len(e) > 0 }

// Error 实现 error 接口，按字段名排序拼接错误信息。
func (e Errors) Error() string {
	if len(e) == 0 {
		return ""
	}
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e[k])
	}
	return strings.Join(parts, "; ")
}

// Map 返回错误集合的普通 map 副本，便于交给模板或 JSON 序列化。
func (e Errors) Map() map[string]string {
	out := make(map[string]string, len(e))
	for k, v := range e {
		out[k] = v
	}
	return out
}

// Merge 合并多组字段错误（先出现者优先，与 Errors.Add 一致）。
func Merge(groups ...map[string]string) Errors {
	out := Errors{}
	for _, group := range groups {
		for k, v := range group {
			out.Add(k, v)
		}
	}
	return out
}
