package validation_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/momochong0/wmcms/validation"
)

func TestErrorsCollection(t *testing.T) {
	errs := validation.Errors{}
	if errs.HasErrors() || errs.Error() != "" {
		t.Fatal("空错误集合不应被判定为有错误")
	}
	errs.Add("b", "第二条")
	errs.Add("a", "第一条")
	errs.Add("b", "被忽略的重复错误")
	if !errs.HasErrors() {
		t.Fatal("Add 后应存在错误")
	}
	if got := errs.Error(); got != "a: 第一条; b: 第二条" {
		t.Fatalf("Error() = %q", got)
	}
	if got := errs.Map(); len(got) != 2 || got["a"] != "第一条" || got["b"] != "第二条" {
		t.Fatalf("Map() = %#v", got)
	}

	// Map 返回副本，修改副本不影响原集合。
	cp := errs.Map()
	cp["a"] = "已修改"
	if errs["a"] != "第一条" {
		t.Fatal("Map 应返回独立副本")
	}
}

func TestMergeKeepsFirstError(t *testing.T) {
	merged := validation.Merge(
		map[string]string{"name": "姓名不能为空"},
		map[string]string{"name": "后出现的错误", "email": "邮箱格式不正确"},
		nil,
	)
	if len(merged) != 2 {
		t.Fatalf("Merge 结果 = %#v", merged)
	}
	if merged["name"] != "姓名不能为空" || merged["email"] != "邮箱格式不正确" {
		t.Fatalf("Merge 应保留先出现的错误: %#v", merged)
	}
}

func TestErrorsAs(t *testing.T) {
	var err error = validation.Errors{"field": "提示"}
	var target validation.Errors
	if !errors.As(err, &target) {
		t.Fatal("errors.As 应能提取 Errors")
	}
	if target["field"] != "提示" {
		t.Fatalf("提取结果 = %#v", target)
	}
	if !strings.Contains(err.Error(), "field: 提示") {
		t.Fatalf("Error() = %q", err.Error())
	}
}
