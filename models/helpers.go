package models

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// Slugify 把任意标题转为 URL 友好的 slug：仅保留 ASCII 小写字母、数字与连字符，
// 其余字符（含中文）视为分隔符。结果为空时调用方应回退到 HashSlug。
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if b.Len() > 0 && !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 80 {
		out = strings.TrimRight(out[:80], "-")
	}
	return out
}

// HashSlug 为无法生成 ASCII slug 的文本（例如纯中文标题）生成稳定的回退 slug，
// 形如 "<prefix>-1a2b3c4d"，相同输入总是得到相同结果。
func HashSlug(prefix, value string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(value)))
	return prefix + "-" + hex.EncodeToString(sum[:4])
}

// formatKB 把字节数格式化为 KB 文本。
func formatKB(size int64) string {
	return fmt.Sprintf("%.1f KB", float64(size)/1024)
}
