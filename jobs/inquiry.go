package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/momochong0/wmcms/services"
)

const NotifyInquiry = "inquiry.notify"

type InquiryPayload struct {
	ID int64 `json:"inquiry_id"`
}

func InquiryDispatcher(q *services.Queue) services.EnqueueInquiry {
	return func(ctx context.Context, tx *sql.Tx, id int64) (int64, error) {
		return q.DispatchTx(ctx, tx, NotifyInquiry, InquiryPayload{ID: id})
	}
}

type InquiryMailer interface {
	Send(context.Context, int64) error
}

func registerInquiry(q *services.Queue, s *services.Inquiries, mailer InquiryMailer) {
	q.Register(NotifyInquiry, func(ctx context.Context, raw json.RawMessage) error {
		var p InquiryPayload
		if err := json.Unmarshal(raw, &p); err != nil || p.ID <= 0 {
			return errors.New("询盘任务编号无效")
		}
		i, err := s.Get(ctx, p.ID)
		if err != nil {
			return err
		}
		if i.MailState == "已发送" {
			return nil
		}
		if mailer == nil {
			return errors.New("邮件通知未启用")
		}
		if err = mailer.Send(ctx, i.ID); err != nil {
			return err
		}
		return s.MarkSent(ctx, i.ID)
	})
}
