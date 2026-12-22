package services

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

var quoteAmount = regexp.MustCompile(`^[0-9]{1,12}([.][0-9]{1,4})?$`)

// 金额用有理数精确相乘，汇总逐行四舍五入后的金额。
func CalculateQuote(lines string) (string, error) {
	var out strings.Builder
	total := new(big.Rat)
	n := 0
	for line := range strings.SplitSeq(lines, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		n++
		v := strings.Split(line, "|")
		for i := range v {
			v[i] = strings.TrimSpace(v[i])
		}
		if len(v) != 3 || v[0] == "" || !quoteAmount.MatchString(v[1]) || !quoteAmount.MatchString(v[2]) || n > 100 {
			return "", ValidationErrors{"lines": "请填写 品名|数量|单价，最多 100 行，数字最多 4 位小数"}
		}
		qty, _ := new(big.Rat).SetString(v[1])
		unit, _ := new(big.Rat).SetString(v[2])
		if qty.Sign() == 0 {
			return "", ValidationErrors{"lines": "数量必须大于零"}
		}
		sum := new(big.Rat).Mul(qty, unit).FloatString(2)
		amount, _ := new(big.Rat).SetString(sum)
		total.Add(total, amount)
		fmt.Fprintf(&out, "%s · %s × %s = %s\n", v[0], v[1], v[2], sum)
	}
	if n == 0 {
		return "", ValidationErrors{"lines": "请填写报价明细"}
	}
	return out.String() + "Total: " + total.FloatString(2), nil
}
