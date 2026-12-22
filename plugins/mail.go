package plugins

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Mail 分收件人记录成功投递，重试只发送剩余邮件。
type Mail struct {
	DB               *sql.DB
	Recipients       string
	Receipts         bool
	Chinese, English string
	Deliver          func(context.Context, int64, string, string, string) error
}

func (m Mail) Send(ctx context.Context, id int64) error {
	var buyer, lang, agent string
	err := m.DB.QueryRowContext(ctx, `SELECT i.email,coalesce(json_extract(i.info,'$.Language'),''),coalesce(u.email,'') FROM inquiries i LEFT JOIN users u ON u.id=i.agent_id AND u.active=1 AND u.role IN ('sales','admin') WHERE i.id=?`, id).Scan(&buyer, &lang, &agent)
	if err != nil {
		return err
	}
	send := func(kind, to, title, body string) error {
		var done bool
		err := m.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM deliveries WHERE inquiry_id=? AND recipient=? AND kind=?)", id, to, kind).Scan(&done)
		if err != nil || done {
			return err
		}
		if err = m.Deliver(ctx, id, to, title, body); err != nil {
			return err
		}
		_, err = m.DB.ExecContext(ctx, "INSERT OR IGNORE INTO deliveries VALUES(?,?,?,?)", id, to, kind, time.Now().Unix())
		return err
	}
	lang = strings.ToLower(lang)
	base, _, _ := strings.Cut(lang, "-")
	number := "#" + strconv.FormatInt(id, 10)
	template := func(kind, title, body string) (string, string, error) {
		var t, b string
		e := m.DB.QueryRowContext(ctx, "SELECT subject,body FROM mail_copy WHERE kind=? AND lang IN (?,?) ORDER BY lang=? DESC LIMIT 1", kind, lang, base, lang).Scan(&t, &b)
		if e == nil {
			title = t
			body = b
		} else if !errors.Is(e, sql.ErrNoRows) {
			return "", "", e
		}
		return strings.ReplaceAll(title, "{number}", number), strings.ReplaceAll(body, "{number}", number), nil
	}
	teamTitle, teamBody, err := template("team", "", "")
	if err != nil {
		return err
	}
	var fails []error
	targets := strings.FieldsFunc(m.Recipients, func(r rune) bool { return r == ',' || r == ';' })
	if agent != "" {
		targets = append(targets, agent)
	}
	if len(targets) == 0 {
		return errors.New("请配置通知收件人")
	}
	for _, target := range targets {
		if err = send("team", strings.TrimSpace(target), teamTitle, teamBody); err != nil {
			fails = append(fails, err)
		}
	}
	if m.Receipts {
		var zh, en string
		e := m.DB.QueryRowContext(ctx, "SELECT zh,en FROM receipt_templates WHERE id=1").Scan(&zh, &en)
		if e == nil {
			m.Chinese = zh
			m.English = en
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}

		title, body := "已收到您的咨询 "+number, m.Chinese
		if base != "zh" && base != "" {
			title, body = "Inquiry received "+number, m.English
		}
		title, body, e = template("receipt", title, body)
		if e != nil {
			return e
		}
		if err = send("receipt", buyer, title, body); err != nil {
			fails = append(fails, err)
		}
	}
	return errors.Join(fails...)
}
