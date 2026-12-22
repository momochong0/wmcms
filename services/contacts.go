package services

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"
)

type ClientContact struct{ Email, Label, Note, Grade, Tags string }

func (s *Inquiries) contacts(ctx context.Context, email string) ([]ClientContact, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT a.email,a.label,coalesce(n.note,''),coalesce(p.grade,''),coalesce(p.tags,'') FROM client_contacts a LEFT JOIN customer_notes n ON n.email=a.email LEFT JOIN customer_profiles p ON p.email=a.email WHERE a.principal=? ORDER BY a.email`, email)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []ClientContact
	for rows.Next() {
		var a ClientContact
		if e = rows.Scan(&a.Email, &a.Label, &a.Note, &a.Grade, &a.Tags); e != nil {
			return nil, e
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// 邮箱映射只改变客户汇总和分单，保留询盘原件、原负责人和原有报价。
func (s *Inquiries) LinkContact(ctx context.Context, id int64, email, label, action string) error {
	email = strings.TrimSpace(email)
	addr, e := mail.ParseAddress(email)
	if e != nil || addr.Address != email || len(email) > 254 || len(label) > 120 {
		return ValidationErrors{"contact": "请检查联系人邮箱和姓名"}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var target string
	e = tx.QueryRowContext(ctx, `SELECT coalesce(a.principal,i.email) FROM inquiries i LEFT JOIN client_contacts a ON a.email=i.email WHERE i.id=? AND i.status<>'spam'`, id).Scan(&target)
	if errors.Is(e, sql.ErrNoRows) {
		return ErrNotFound
	}
	if e != nil {
		return e
	}
	if strings.EqualFold(email, target) {
		return ValidationErrors{"contact": "不能合并主邮箱自身"}
	}
	if action == "unlink" {
		_, e = tx.ExecContext(ctx, "DELETE FROM client_contacts WHERE email=? AND principal=?", email, target)
	} else {
		var existing string
		e = tx.QueryRowContext(ctx, "SELECT principal FROM client_contacts WHERE email=?", email).Scan(&existing)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if existing != "" && !strings.EqualFold(existing, target) {
			return ValidationErrors{"contact": "此邮箱已关联其他客户，请先解除关联"}
		}
		if _, e = tx.ExecContext(ctx, "UPDATE client_contacts SET principal=? WHERE principal=?", target, email); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO client_contacts(email,principal,label) VALUES(?,?,?) ON CONFLICT(email) DO UPDATE SET label=excluded.label", email, target, label)
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Inquiries) BatchAssign(ctx context.Context, ids string, owner int64, author string) error {
	values := strings.Split(ids, ",")
	if len(values) > 200 {
		return ValidationErrors{"ids": "单次最多分配 200 条"}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var name string
	e = tx.QueryRowContext(ctx, "SELECT name FROM users WHERE active=1 AND role IN ('admin','sales') AND id=?", owner).Scan(&name)
	if errors.Is(e, sql.ErrNoRows) {
		return ValidationErrors{"owner": "请选择在职负责人"}
	}
	if e != nil {
		return e
	}
	seen := map[int64]bool{}
	for _, v := range values {
		id, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if e != nil || id <= 0 || seen[id] {
			return ValidationErrors{"ids": "编号无效或重复"}
		}
		seen[id] = true
		r, e := tx.ExecContext(ctx, "UPDATE inquiries SET agent_id=?,reminded_at=NULL WHERE id=? AND status<>'spam'", owner, id)
		if e != nil {
			return e
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return ValidationErrors{"ids": "询盘不存在或已标记垃圾，整批取消"}
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO followups(inquiry_id,author,note,created_at) VALUES(?,?,?,?)", id, author, "批量转交给 "+name, time.Now().Unix()); e != nil {
			return e
		}
	}
	return tx.Commit()
}
