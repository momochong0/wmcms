package feature_test

import (
	"context"
	"github.com/momochong0/wmcms/models"
	"net/url"
	"strconv"
	"testing"
)

func TestSalesScope(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	u, err := e.auth.CreateUser(ctx, "业务甲", "sales@example.org", "sales12345", models.RoleSales)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.db.Exec(`INSERT INTO inquiries(owner,token,name,email,company,country,message,items,created_at,agent_id) VALUES('a','1','客户一','one@example.org','','','需求一','[]',1,?),('b','2','客户二','two@example.org','','','需求二','[]',1,NULL)`, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := e.login(u.Email, "sales12345")
	list := c.get("/admin/inquiries")
	mustStatus(t, list, 200)
	mustContain(t, list, "客户一", "我的询盘", "业务员")
	mustNotContain(t, list, "客户二", "客户档案与渠道统计")
	csrf := csrfFrom(t, list)
	for _, p := range []string{"/admin/products", "/admin/articles", "/admin/media", "/admin/customers", "/admin/audit"} {
		mustStatus(t, c.get(p), 403)
	}
	mustStatus(t, c.get("/admin/inquiries/2"), 404)
	mustContain(t, c.get("/admin/inquiries/1"), "需求一")
	form := url.Values{"csrf_token": {csrf}, "note": {"已回电"}, "status": {"contacted"}}
	mustStatus(t, c.postForm("/admin/inquiries/1/follow", form), 303)
	mustStatus(t, c.postForm("/admin/inquiries/1/status", form), 303)
	mustStatus(t, c.postForm("/admin/inquiries/1/retry", form), 403)
	mustStatus(t, c.postForm("/admin/inquiries/2/status", form), 404)
	form.Set("agent", strconv.FormatInt(e.adminID, 10))
	mustStatus(t, c.postForm("/admin/inquiries/1/follow", form), 403)
	a := e.login("admin@example.com", "admin12345")
	page := a.get("/admin/inquiries/1")
	mustContain(t, page, "业务甲", "已回电", "已联系")
	form.Set("csrf_token", csrfFrom(t, page))
	mustStatus(t, a.postForm("/admin/inquiries/1/follow", form), 303)
	mustStatus(t, c.get("/admin/inquiries/1"), 404)
	mustNotContain(t, c.get("/admin/inquiries"), "客户一")
}
