package plugins

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
)

// 分单规则按配置顺序匹配。无效人员自动跳过，未匹配的询盘走轮转。
type Rule struct {
	Field, Match string
	Agent        int64
}

func Rules(raw string) ([]Rule, error) {
	var rules []Rule
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		field, pair, _ := strings.Cut(part, ":")
		value, agent, _ := strings.Cut(pair, "=")
		id, e := strconv.ParseInt(strings.TrimSpace(agent), 10, 64)
		value = strings.TrimSpace(value)
		if e != nil || id < 1 || value == "" || (field != "country" && field != "language" && field != "sku" && field != "category") {
			return nil, errors.New("分单规则格式错误，应为 country:国家=业务员编号，多条用分号分隔")
		}
		rules = append(rules, Rule{field, value, id})
	}
	return rules, nil
}
func Dispatcher(rules []Rule, crm bool) func(context.Context, *sql.Tx, int64, string) error {
	return func(ctx context.Context, tx *sql.Tx, id int64, email string) error {
		var who int64
		e := tx.QueryRowContext(ctx, `SELECT coalesce((SELECT p.owner FROM customer_profiles p JOIN users u ON p.owner=u.id WHERE ? AND p.email=coalesce((SELECT principal FROM client_contacts WHERE email=?),?) AND u.active=1 AND u.role IN ('admin','sales')),(SELECT i.agent_id FROM inquiries i JOIN users u ON u.id=i.agent_id WHERE i.email=? COLLATE NOCASE AND i.status<>'spam' AND u.active=1 AND u.role IN ('admin','sales') ORDER BY i.id DESC LIMIT 1),0)`, crm, email, email, email).Scan(&who)
		if e != nil {
			return e
		}
		for _, rule := range rules {
			if who != 0 {
				break
			}
			var match bool
			e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM inquiries i JOIN users u ON u.id=? WHERE i.id=? AND u.active=1 AND u.role IN ('admin','sales') AND CASE ? WHEN 'country' THEN trim(i.country)=? COLLATE NOCASE WHEN 'language' THEN json_extract(i.info,'$.Language')=? COLLATE NOCASE WHEN 'sku' THEN EXISTS(SELECT 1 FROM json_each(i.items) j WHERE json_extract(j.value,'$.SKU')=? COLLATE NOCASE) WHEN 'category' THEN EXISTS(SELECT 1 FROM json_each(i.items) j JOIN products p ON p.id=json_extract(j.value,'$.ProductID') WHERE p.category_id=?) END)`, rule.Agent, id, rule.Field, rule.Match, rule.Match, rule.Match, rule.Match).Scan(&match)
			if e != nil {
				return e
			}
			if match {
				who = rule.Agent
			}
		}
		_, e = tx.ExecContext(ctx, `UPDATE inquiries SET agent_id=coalesce(nullif(?,0),(SELECT id FROM users WHERE role='sales' AND active=1 ORDER BY id<=coalesce((SELECT agent_id FROM inquiries WHERE agent_id IS NOT NULL ORDER BY id DESC LIMIT 1),0),id LIMIT 1)) WHERE id=?`, who, id)
		return e
	}
}
