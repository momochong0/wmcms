package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/momochong0/wmcms/models"
	"strings"
	"time"
	"unicode/utf8"
)

type Followup struct {
	Author, Note string
	Created      time.Time
}
type Assignment struct {
	AgentID                     int64
	Due, Note, Source, Campaign string
	History                     []Followup
}
type Agent struct {
	ID   int64
	Name string
}

func (s *Inquiries) Agents(ctx context.Context) ([]Agent, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name FROM users WHERE active=1 AND role IN (?,?) ORDER BY name", models.RoleAdmin, models.RoleSales)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var agents []Agent
	for rows.Next() {
		var a Agent
		if err = rows.Scan(&a.ID, &a.Name); err != nil {
			return nil, err
		}
		agents = append(agents, a)
	}
	return agents, rows.Err()
}
func (s *Inquiries) Assignment(ctx context.Context, id int64) (Assignment, error) {
	var a Assignment
	var due sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT coalesce(agent_id,0),due_at,source,campaign FROM inquiries WHERE id=?", id).Scan(&a.AgentID, &due, &a.Source, &a.Campaign)
	if err != nil {
		return a, err
	}
	if due.Valid {
		a.Due = timeFromUnix(due.Int64).Format("2006-01-02T15:04")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT author,note,created_at FROM followups WHERE inquiry_id=? ORDER BY id DESC", id)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Followup
		var t int64
		if err = rows.Scan(&f.Author, &f.Note, &t); err != nil {
			return a, err
		}
		f.Created = timeFromUnix(t)
		a.History = append(a.History, f)
	}
	return a, rows.Err()
}
func (s *Inquiries) Follow(ctx context.Context, id int64, actor *models.User, a Assignment) error {
	scope := int64(0)
	if !actor.IsAdmin() {
		if !actor.IsSales() || actor.ID <= 0 || actor.ID != a.AgentID {
			return ErrForbidden
		}
		scope = actor.ID
	}
	note := strings.TrimSpace(a.Note)
	if note == "" || utf8.RuneCountInString(note) > 2000 {
		return ValidationErrors{"note": "请填写 1 至 2000 字的跟进说明"}
	}
	var due any
	when := "未设期限"
	if a.Due != "" {
		d, err := time.ParseInLocation("2006-01-02T15:04", a.Due, time.Local)
		if err != nil {
			return ValidationErrors{"due": "跟进时间格式无效"}
		}
		due = d.Unix()
		when = d.Format("2006-01-02 15:04")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	agent := "未分配"
	if a.AgentID != 0 {
		err = tx.QueryRowContext(ctx, "SELECT name FROM users WHERE id=? AND active=1 AND role IN (?,?)", a.AgentID, models.RoleAdmin, models.RoleSales).Scan(&agent)
		if errors.Is(err, sql.ErrNoRows) {
			return ValidationErrors{"agent": "请选择有询盘权限的在职负责人"}
		}
		if err != nil {
			return err
		}
	}
	r, err := tx.ExecContext(ctx, "UPDATE inquiries SET agent_id=nullif(?,0),due_at=?,reminded_at=NULL WHERE id=? AND (?=0 OR agent_id=?)", a.AgentID, due, id, scope, scope)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO followups(inquiry_id,author,note,created_at) VALUES(?,?,?,?)", id, actor.Name, agent+" · "+when+" · "+note, time.Now().Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

// 到期提醒先原子认领，通知写入失败则允许下轮重试。
func (s *Inquiries) Remind(ctx context.Context, now time.Time, notifications *Notifications) (int, error) {
	count := 0
	for count < 100 {
		var id, agent int64
		err := s.db.QueryRowContext(ctx, `UPDATE inquiries SET reminded_at=? WHERE id=(SELECT id FROM inquiries WHERE due_at<=? AND reminded_at IS NULL AND status NOT IN ('won','lost','spam') ORDER BY due_at LIMIT 1) RETURNING id,coalesce((SELECT id FROM users WHERE id=inquiries.agent_id AND active=1 AND role IN (?,?)),0)`, now.Unix(), now.Unix(), models.RoleAdmin, models.RoleSales).Scan(&id, &agent)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return count, err
		}
		link := fmt.Sprintf("/admin/inquiries/%d", id)
		title := fmt.Sprintf("询盘 #%d 跟进已到期", id)
		if agent > 0 {
			_, err = notifications.Notify(ctx, agent, "warning", title, "请及时处理", link)
		} else {
			_, err = notifications.NotifyAdmins(ctx, "warning", title, "请及时处理", link)
		}
		if err != nil {
			_, _ = s.db.ExecContext(ctx, "UPDATE inquiries SET reminded_at=NULL WHERE id=? AND reminded_at=?", id, now.Unix())
			return count, err
		}
		count++
	}
	return count, nil
}

type Customer struct {
	ID                                  int64
	Name, Email, Company, Country, Note string
	Count                               int
}
type Channel struct {
	Source, Campaign string
	Total, Won       int
}

func (s *Inquiries) Customers(ctx context.Context, q string, page int) ([]Customer, int, error) {
	const group = ` FROM inquiries i LEFT JOIN client_contacts a ON a.email=i.email WHERE i.status<>'spam' GROUP BY coalesce(a.principal,i.email) COLLATE NOCASE HAVING max(instr(lower(i.email||' '||coalesce(a.principal,'')||' '||i.name||' '||i.company),lower(?)))>0`
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT 1"+group+")", q).Scan(&n); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT i.id,i.name,g.principal,i.company,i.country,coalesce(c.note,''),g.n FROM (SELECT coalesce(a.principal,i.email) principal,max(i.id) last,count(*) n`+group+`) g JOIN inquiries i ON i.id=g.last LEFT JOIN customer_notes c ON c.email=g.principal ORDER BY i.id DESC LIMIT 20 OFFSET ?`, q, max(0, min(page-1, (n-1)/20))*20)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var list []Customer
	for rows.Next() {
		var r Customer
		if err = rows.Scan(&r.ID, &r.Name, &r.Email, &r.Company, &r.Country, &r.Note, &r.Count); err != nil {
			return nil, 0, err
		}
		list = append(list, r)
	}
	return list, n, rows.Err()
}
func (s *Inquiries) CustomerNote(ctx context.Context, id int64, note string) error {
	if utf8.RuneCountInString(note) > 1000 {
		return ValidationErrors{"note": "客户备注最多 1000 字"}
	}
	r, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO customer_notes(email,note) SELECT coalesce(a.principal,i.email),? FROM inquiries i LEFT JOIN client_contacts a ON a.email=i.email WHERE i.id=? AND status<>'spam'", strings.TrimSpace(note), id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Inquiries) Channels(ctx context.Context) ([]Channel, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT source,campaign,count(*),sum(status='won') FROM inquiries WHERE status<>'spam' GROUP BY source,campaign ORDER BY count(*) DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var r Channel
		if err = rows.Scan(&r.Source, &r.Campaign, &r.Total, &r.Won); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *Inquiries) Maintain(ctx context.Context, now time.Time, ttl time.Duration) (string, error) {
	r, err := s.db.ExecContext(ctx, "DELETE FROM inquiry_baskets WHERE updated_at<?", now.Add(-ttl).Unix())
	if err != nil {
		return "", err
	}
	b, _ := r.RowsAffected()
	r, err = s.db.ExecContext(ctx, `UPDATE jobs SET reserved_at=NULL,available_at=?,failed_at=CASE WHEN attempts>=max_attempts THEN ? ELSE NULL END,last_error='投递进程中断' WHERE job='inquiry.notify' AND failed_at IS NULL AND reserved_at<?`, now.Unix(), now.Unix(), now.Add(-5*time.Minute).Unix())
	if err != nil {
		return "", err
	}
	j, _ := r.RowsAffected()
	return fmt.Sprintf("清理询价篮 %d，处理超时邮件 %d", b, j), nil
}
