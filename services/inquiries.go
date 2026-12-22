package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/validation"
)

// EnqueueInquiry 在调用方事务中登记邮件任务，nil 表示未启用邮件。
type EnqueueInquiry func(context.Context, *sql.Tx, int64) (int64, error)
type Inquiries struct {
	Spam     func(string) bool
	db       *sql.DB
	enqueue  EnqueueInquiry
	Dispatch func(context.Context, *sql.Tx, int64, string) error
}

func NewInquiries(db *sql.DB, enqueue EnqueueInquiry) *Inquiries {
	return &Inquiries{db: db, enqueue: enqueue}
}

func readBasket(ctx context.Context, db dbtx, owner string) (models.Basket, error) {
	var b models.Basket
	var raw string
	err := db.QueryRowContext(ctx, "SELECT token,items FROM inquiry_baskets WHERE owner=?", owner).Scan(&b.Token, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	err = json.Unmarshal([]byte(raw), &b.Items)
	return b, err
}

func (s *Inquiries) Basket(ctx context.Context, owner string) (models.Basket, error) {
	return readBasket(ctx, s.db, owner)
}

type BasketChange struct {
	Action, Token string
	Index         int
	Item          models.InquiryItem
}

func checkItem(ctx context.Context, db dbtx, item models.InquiryItem) (models.InquiryItem, error) {
	p, err := productByID(ctx, db, item.ProductID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return item, err
	}
	if p.Status != "published" || p.Revision != item.Revision {
		return item, ValidationErrors{"items": fmt.Sprintf("产品 #%d 已更新或下架，请移除该项后重新选择", item.ProductID)}
	}
	if !slices.Contains(p.Specifications(), item.Spec) || !slices.Contains(p.UnitOptions(), item.Unit) {
		return item, ValidationErrors{"items": "请选择产品提供的规格和单位"}
	}
	for _, option := range p.Options() {
		if option.Spec == item.Spec {
			p.SKU = option.SKU
			p.MOQ = option.MOQ
			item.Price = option.Price
			item.Lead = option.Lead
			item.Currency = p.Details.Currency
			break
		}
	}
	if item.Quantity < p.MOQ || item.Quantity > 1000000 {
		return item, ValidationErrors{"quantity": fmt.Sprintf("采购数量须为 %d 至 1000000 的整数", p.MOQ)}
	}
	item.Name = p.Name
	item.EnglishName = p.EnglishName
	item.Model = p.Model
	item.SKU = p.SKU
	item.UnitOptions = p.UnitOptions()
	return item, nil
}

func staleBasket() error {
	return ValidationErrors{"items": "询价篮已变化，请核对当前产品后再提交"}
}

// Change 先取得 SQLite 写锁再读取篮子。修改和删除要求版本一致，避免多标签页误删。
func (s *Inquiries) Change(ctx context.Context, owner string, ch BasketChange) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE inquiry_baskets SET updated_at=? WHERE owner=?", time.Now().Unix(), owner); err != nil {
		return err
	}
	b, err := readBasket(ctx, tx, owner)
	if err != nil {
		return err
	}
	item := ch.Item
	switch ch.Action {
	case "add":
	case "remove", "update":
		if b.Token != ch.Token || ch.Index < 0 || ch.Index >= len(b.Items) {
			return staleBasket()
		}
		item = b.Items[ch.Index]
		item.Quantity = ch.Item.Quantity
		if ch.Item.Unit != "" {
			item.Unit = ch.Item.Unit
		}
		b.Items = slices.Delete(b.Items, ch.Index, ch.Index+1)
	default:
		return ValidationErrors{"action": "未知的询价篮操作"}
	}
	if ch.Action != "remove" {
		item, err = checkItem(ctx, tx, item)
		if err != nil {
			return err
		}
		merged := false
		for i, other := range b.Items {
			if other.ProductID == item.ProductID && other.Revision == item.Revision && other.Spec == item.Spec && other.Unit == item.Unit {
				if other.Quantity+item.Quantity > 1000000 {
					return ValidationErrors{"quantity": "合并后数量超过 1000000"}
				}
				b.Items[i].Quantity += item.Quantity
				merged = true
				break
			}
		}
		if !merged {
			b.Items = append(b.Items, item)
		}
		if len(b.Items) > 50 {
			return ValidationErrors{"items": "每次询价最多 50 项"}
		}
	}
	if len(b.Items) == 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM inquiry_baskets WHERE owner=?", owner)
	} else {
		raw, e := json.Marshal(b.Items)
		if e != nil {
			return e
		}
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO inquiry_baskets(owner,token,items,updated_at) VALUES(?,?,?,?)", owner, rand.Text(), string(raw), time.Now().Unix())
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Submit 在一次事务内消费指定版本的篮子、保存产品快照并入队。重放只返回原编号。
func (s *Inquiries) Submit(ctx context.Context, owner, token string, in models.Contact) (int64, bool, error) {
	return s.submit(ctx, owner, token, in, false)
}
func (s *Inquiries) Contact(ctx context.Context, owner, token string, in models.Contact) (int64, bool, error) {
	if token == "" || owner == "" {
		return 0, false, staleBasket()
	}
	return s.submit(ctx, owner, "contact-"+token, in, true)
}
func (s *Inquiries) submit(ctx context.Context, owner, token string, in models.Contact, direct bool) (int64, bool, error) {
	for _, v := range []string{in.Info.Phone, in.Info.WhatsApp, in.Info.Port, in.Info.Website} {
		if len(v) > 250 {
			return 0, false, ValidationErrors{"contact": "联系信息过长"}
		}
	}
	if !slices.Contains([]string{"", "quote", "sample", "custom", "catalog", "partner", "general"}, in.Info.Kind) {
		return 0, false, ValidationErrors{"kind": "请选择有效类型"}
	}
	if len(in.Attachment) > 0 {
		ext, err := AttachmentType(in.Attachment)
		if err != nil {
			return 0, false, err
		}
		in.Info.FileType = ext
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	in.Message = strings.TrimSpace(in.Message)
	v := validation.Make(map[string]any{"name": in.Name, "email": in.Email, "company": in.Company, "country": in.Country, "message": in.Message}, validation.Rules{"name": "required|max:100", "email": "required|email", "company": "max:160", "country": "max:100", "message": "required|max:4000"}, validation.Labels(map[string]string{"name": "姓名", "email": "邮箱", "company": "公司", "country": "国家或地区", "message": "采购需求"}))
	if errs := v.Errors(); errs.HasErrors() {
		return 0, false, errs
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	var raw string
	var id int64
	if direct {
		_, err = tx.ExecContext(ctx, "UPDATE inquiries SET token=token WHERE token=?", token)
		if err != nil {
			return 0, false, err
		}
		err = tx.QueryRowContext(ctx, "SELECT id FROM inquiries WHERE token=? AND owner=?", token, owner).Scan(&id)
		if !errors.Is(err, sql.ErrNoRows) {
			return id, false, err
		}
		raw = "[]"
		err = nil
	} else {
		err = tx.QueryRowContext(ctx, "DELETE FROM inquiry_baskets WHERE owner=? AND token=? RETURNING items", owner, token).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(ctx, "SELECT id FROM inquiries WHERE token=? AND owner=?", token, owner).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, false, staleBasket()
			}
			return id, false, err
		}
	}
	if err != nil {
		return 0, false, err
	}
	var items []models.InquiryItem
	if err = json.Unmarshal([]byte(raw), &items); err != nil {
		return 0, false, err
	}
	if len(items) == 0 && !direct {
		return 0, false, staleBasket()
	}
	for idx, item := range items {
		items[idx].UnitOptions = nil
		if _, err = checkItem(ctx, tx, item); err != nil {
			return 0, false, err
		}
	}
	snapshot, err := json.Marshal(items)
	if err != nil {
		return 0, false, err
	}
	raw = string(snapshot)
	err = tx.QueryRowContext(ctx, "INSERT INTO inquiries(owner,token,name,email,company,country,message,items,created_at,source,campaign) VALUES(?,?,?,?,?,?,?,?,?,?,?) RETURNING id", owner, token, in.Name, in.Email, in.Company, in.Country, in.Message, raw, time.Now().Unix(), truncateRunes(in.Source, 100), truncateRunes(in.Campaign, 100)).Scan(&id)
	if err != nil {
		return 0, false, err
	}
	meta, err := json.Marshal(in.Info)
	if err != nil {
		return 0, false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE inquiries SET info=?,attachment=? WHERE id=?", string(meta), in.Attachment, id); err != nil {
		return 0, false, err
	}
	spam := s.Spam != nil && s.Spam(in.Message)
	if spam {
		if _, err = tx.ExecContext(ctx, "UPDATE inquiries SET status='spam' WHERE id=?", id); err != nil {
			return 0, false, err
		}
	}
	if !spam && s.Dispatch != nil {
		if err = s.Dispatch(ctx, tx, id, in.Email); err != nil {
			return 0, false, err
		}
	}
	if !spam && s.enqueue != nil {
		if err = s.queueMail(ctx, tx, id); err != nil {
			return 0, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, false, err
	}
	return id, true, nil
}

func (s *Inquiries) queueMail(ctx context.Context, tx *sql.Tx, id int64) error {
	job, err := s.enqueue(ctx, tx, id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE inquiries SET mail_job_id=? WHERE id=?", job, id)
	return err
}

// 邮件状态以任务表为准，已清理的失败任务仍可由管理员重新入队。
const mailState = `CASE WHEN i.sent_at IS NOT NULL THEN '已发送' WHEN i.mail_job_id IS NULL THEN '未启用'
 WHEN j.id IS NULL OR j.failed_at IS NOT NULL THEN '发送失败' WHEN j.reserved_at IS NOT NULL THEN '发送中'
 WHEN j.attempts>0 THEN '等待重试' ELSE '待发送' END`
const inquiryFrom = " FROM inquiries i LEFT JOIN jobs j ON j.id=i.mail_job_id"

func (s *Inquiries) List(ctx context.Context, page int, unsent bool) ([]models.Inquiry, int, error) {
	return s.ListAssigned(ctx, page, unsent, 0)
}

// ListAssigned 以负责人限定列表及计数，零值用于管理员。
func (s *Inquiries) ListAssigned(ctx context.Context, page int, unsent bool, scope int64) ([]models.Inquiry, int, error) {
	return s.Filter(ctx, InquiryFilter{Page: page, Unsent: unsent, Scope: scope})
}

type InquiryFilter struct {
	Page                                                int
	Scope                                               int64
	Unsent                                              bool
	Q, Country, Status, Agent, Product, Start, End, Due string
}

func (s *Inquiries) Filter(ctx context.Context, f InquiryFilter) ([]models.Inquiry, int, error) {
	page, unsent := f.Page, f.Unsent
	from := inquiryFrom + " WHERE (?=0 OR i.agent_id=?)"
	args := []any{f.Scope, f.Scope}
	for _, test := range []struct{ v, q string }{{f.Q, "instr(lower(i.name||' '||i.company||' '||i.email),lower(?))>0"}, {f.Country, "i.country=? COLLATE NOCASE"}, {f.Status, "i.status=?"}, {f.Agent, "coalesce(i.agent_id,0)=?+0"}, {f.Product, "instr(lower(i.items),lower(?))>0"}, {f.Start, "date(i.created_at,'unixepoch','localtime')>=?"}, {f.End, "date(i.created_at,'unixepoch','localtime')<=?"}} {
		if test.v != "" {
			from += " AND " + test.q
			args = append(args, test.v)
		}
	}
	if f.Due == "today" || f.Due == "overdue" {
		from += " AND i.status NOT IN ('won','lost','spam')"
		if f.Due == "today" {
			from += " AND date(i.due_at,'unixepoch','localtime')=date('now','localtime')"
		} else {
			from += " AND i.due_at<unixepoch()"
		}
	}
	if unsent {
		from += " AND i.sent_at IS NULL"
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*)"+from, args...).Scan(&n); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT i.id,i.name,i.email,i.company,i.country,i.status,i.created_at,"+mailState+from+" ORDER BY i.id DESC LIMIT 12 OFFSET ?", append(args, (max(1, min(page, (n+11)/12))-1)*12)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var list []models.Inquiry
	for rows.Next() {
		var i models.Inquiry
		var created int64
		if err = rows.Scan(&i.ID, &i.Name, &i.Email, &i.Company, &i.Country, &i.Status, &created, &i.MailState); err != nil {
			return nil, 0, err
		}
		i.CreatedAt = timeFromUnix(created)
		list = append(list, i)
	}
	return list, n, rows.Err()
}

func (s *Inquiries) Get(ctx context.Context, id int64) (models.Inquiry, error) {
	return s.GetAssigned(ctx, id, 0)
}

func (s *Inquiries) GetAssigned(ctx context.Context, id, scope int64) (models.Inquiry, error) {
	var i models.Inquiry
	var created int64
	var raw, info string
	err := s.db.QueryRowContext(ctx, "SELECT i.id,i.name,i.email,i.company,i.country,i.info,i.message,i.items,i.created_at,i.status,"+mailState+inquiryFrom+" WHERE i.id=? AND (?=0 OR i.agent_id=?)", id, scope, scope).Scan(&i.ID, &i.Name, &i.Email, &i.Company, &i.Country, &info, &i.Message, &raw, &created, &i.Status, &i.MailState)
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrNotFound
	}
	if err != nil {
		return i, err
	}
	i.CreatedAt = timeFromUnix(created)
	if err = json.Unmarshal([]byte(info), &i.Info); err != nil {
		return i, err
	}
	err = json.Unmarshal([]byte(raw), &i.Items)
	return i, err
}

func (s *Inquiries) SetStatus(ctx context.Context, id int64, status string, scope int64) error {
	if (models.Inquiry{Status: status}).StatusText() == "" {
		return ValidationErrors{"status": "未知的询盘状态"}
	}
	r, err := s.db.ExecContext(ctx, "UPDATE inquiries SET status=? WHERE id=? AND (?=0 OR agent_id=?)", status, id, scope, scope)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Inquiries) Retry(ctx context.Context, id int64) error {
	if s.enqueue == nil {
		return ValidationErrors{"mail": "请先启用邮件通知"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 只替换最终失败的任务，避免与自动重试和 CLI 重试并发重复投递。
	_, err = tx.ExecContext(ctx, "DELETE FROM jobs WHERE failed_at IS NOT NULL AND id=(SELECT mail_job_id FROM inquiries WHERE id=? AND sent_at IS NULL)", id)
	if err != nil {
		return err
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, "SELECT i.status<>'spam' AND i.sent_at IS NULL AND j.id IS NULL"+inquiryFrom+" WHERE i.id=?", id).Scan(&eligible)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !eligible {
		return ValidationErrors{"mail": "邮件已发送或正在处理"}
	}
	if err = s.queueMail(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Inquiries) MarkSent(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE inquiries SET sent_at=? WHERE id=?", time.Now().Unix(), id)
	return err
}
