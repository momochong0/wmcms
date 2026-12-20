package bootstrap

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// LoadEnv 读取 .env 文件并把键值写入进程环境变量。
// 规则与常见 dotenv 实现一致：忽略空行与 # 注释、支持可选的 "export " 前缀、
// 支持单引号/双引号包裹的值；已存在的环境变量不会被覆盖（真实环境优先）。
// 文件不存在时返回 nil。
func LoadEnv(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	content = strings.TrimPrefix(content, "\ufeff")
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if !validEnvKey(key) {
			continue
		}
		value = parseEnvValue(value)
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}

func validEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r == '_':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

func parseEnvValue(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	switch value[0] {
	case '"':
		// 双引号：支持转义；找到结尾引号后忽略其后的内容。
		if end := findClosingQuote(value[1:], '"'); end >= 0 {
			inner := value[1 : end+1]
			if unquoted, err := strconv.Unquote(`"` + inner + `"`); err == nil {
				return unquoted
			}
			return inner
		}
		return strings.Trim(value, `"`)
	case '\'':
		// 单引号：按字面量处理，不做转义。
		if end := findClosingQuote(value[1:], '\''); end >= 0 {
			return value[1 : end+1]
		}
		return strings.Trim(value, "'")
	default:
		// 未加引号：允许行尾注释（空白 + #）。
		if idx := strings.Index(value, " #"); idx >= 0 {
			value = value[:idx]
		}
		if idx := strings.Index(value, "\t#"); idx >= 0 {
			value = value[:idx]
		}
		return strings.TrimSpace(value)
	}
}

// findClosingQuote 查找 s 中第一个未被反斜杠转义的 quote 的位置；找不到返回 -1。
func findClosingQuote(s string, quote byte) int {
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if quote == '"' && c == '\\' {
			escaped = true
			continue
		}
		if c == quote {
			return i
		}
	}
	return -1
}
