package plugins

import (
	"regexp"
	"strings"
)

type Field struct {
	Key, ZH, EN string
	Required    bool
}

func Fields(raw string) []Field {
	key := regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	var out []Field
	seen := map[string]bool{}
	for part := range strings.SplitSeq(raw, ";") {
		v := strings.Split(strings.TrimSpace(part), "|")
		if len(v) < 3 || !key.MatchString(v[0]) || seen[v[0]] || len(out) >= 12 {
			continue
		}
		seen[v[0]] = true
		out = append(out, Field{v[0], v[1], v[2], len(v) == 4 && v[3] == "required"})
	}
	return out
}
func SpamFilter(terms string) func(string) bool {
	return func(body string) bool {
		body = strings.ToLower(body)
		for part := range strings.SplitSeq(terms, ";") {
			part = strings.TrimSpace(strings.ToLower(part))
			if part != "" && strings.Contains(body, part) {
				return true
			}
		}
		return strings.Count(body, "https://")+strings.Count(body, "http://") >= 5
	}
}
