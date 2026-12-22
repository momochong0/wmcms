package feature_test

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/jobs"
	"github.com/momochong0/wmcms/services"
)

type testMailer struct {
	fail  bool
	calls int
}

func (m *testMailer) Send(ctx context.Context, id int64) error {
	m.calls++
	if m.fail {
		return errors.New("模拟通知失败")
	}
	return nil
}

func TestProductInquiryWorkflow(t *testing.T) {
	t.Setenv("MAIL_ENABLED", "true")
	e := newTestEnv(t, false)
	ctx := context.Background()
	svc := webman.MustResolve[*services.Inquiries]()
	mail := &testMailer{fail: true}
	jobs.RegisterAll(e.queue, e.articles, svc, mail)
	admin := e.login("admin@example.com", "admin12345")
	csrf := pageCSRF(t, admin, "/admin/products/create")
	product := url.Values{"csrf_token": {csrf}, "name": {"出口设备"}, "model": {"Model-1"}, "sku": {"X01"}, "units": {"PCS\nBOX"}, "moq": {"2"}, "specs": {"红色\n蓝色"}, "status": {"draft"}}
	mustStatus(t, admin.postForm("/admin/products", product), 303)
	mustStatus(t, admin.postForm("/admin/products", product), 422)
	mustContain(t, admin.get("/admin/products"), "出口设备", "草稿")
	mustContain(t, admin.get("/admin/products/1/edit"), "Model-1")
	visitor := e.client()
	mustStatus(t, visitor.get("/products/1"), 404)
	mustNotContain(t, visitor.get("/products"), "出口设备")
	product.Set("status", "published")
	mustStatus(t, admin.postForm("/admin/products/1", product), 303)
	mustContain(t, visitor.get("/products"), "出口设备")
	detail := visitor.get("/products/1")
	mustContain(t, detail, "Model-1", "蓝色", "BOX")
	form := url.Values{"action": {"add"}, "product_id": {"1"}, "revision": {"2"}, "quantity": {"2"}, "spec": {"红色"}, "unit": {"PCS"}}
	mustStatus(t, visitor.postForm("/inquiry/basket", form), 403)
	form.Set("csrf_token", csrfFrom(t, detail))
	mustStatus(t, visitor.postForm("/inquiry/basket", form), 303)
	basket := visitor.get("/inquiry")
	mustContain(t, basket, "Model-1", "红色")
	matches := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(basket.Body.String())
	if len(matches) != 2 {
		t.Fatal("找不到询价篮版本")
	}
	contact := url.Values{"csrf_token": {csrfFrom(t, basket)}, "token": {matches[1]}, "name": {"客户甲"}, "email": {"invalid"}, "message": {"需要报价"}}
	invalid := visitor.postForm("/inquiry", contact)
	mustStatus(t, invalid, 422)
	mustContain(t, invalid, "客户甲", "需要报价", "邮箱")
	contact.Set("email", "buyer@example.org")
	mustStatus(t, visitor.postForm("/inquiry", contact), 303)
	mustContain(t, visitor.get("/inquiry"), "询盘 #1 已收到")
	mustStatus(t, visitor.postForm("/inquiry", contact), 303)
	if stats, err := e.queue.Stats(ctx); err != nil || stats.Total != 1 {
		t.Fatalf("队列状态异常 %+v %v", stats, err)
	}
	if _, n, err := svc.List(ctx, 1, false); err != nil || n != 1 {
		t.Fatalf("重复建单 %d %v", n, err)
	}
	product.Set("model", "Model-2")
	mustStatus(t, admin.postForm("/admin/products/1", product), 303)
	mustStatus(t, visitor.get("/admin/inquiries"), 302)
	editor := e.login("editor@example.com", "editor12345")
	mustStatus(t, editor.get("/admin/inquiries/1"), 403)
	mustContain(t, admin.get("/admin/inquiries?unsent=1"), "客户甲", "待发送")
	mustContain(t, admin.get("/admin/inquiries/1"), "buyer@example.org", "Model-1", "2 PCS")
	mustContain(t, admin.get("/admin/notifications"), "收到新询盘")
	post := url.Values{"csrf_token": {csrf}, "status": {"quoted"}}
	mustStatus(t, admin.postForm("/admin/inquiries/1/status", post), 303)
	now := time.Now().Add(time.Minute)
	e.queue.SetClock(func() time.Time { return now })
	for i := 0; i < 3; i++ {
		r, err := e.queue.WorkOnce(ctx)
		if err != nil || r.Err == nil || r.Failed != (i == 2) {
			t.Fatalf("自动重试异常 %+v %v", r, err)
		}
		now = now.Add(time.Hour)
	}
	mustContain(t, admin.get("/admin/inquiries/1"), "发送失败", "已报价")
	mustStatus(t, admin.postForm("/admin/inquiries/1/retry", post), 303)
	mustStatus(t, admin.postForm("/admin/inquiries/1/retry", post), 422)
	mail.fail = false
	r, err := e.queue.WorkOnce(ctx)
	if err != nil || r.Err != nil || mail.calls != 4 {
		t.Fatalf("重新发送异常 %+v %v", r, err)
	}
	mustContain(t, admin.get("/admin/inquiries/1"), "已发送")
	mustNotContain(t, admin.get("/admin/inquiries?unsent=1"), "客户甲")
}
