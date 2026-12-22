package services

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/momochong0/wmcms/models"
)

func TestInquiryBasketAndAtomicSubmission(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	products := NewProducts(db)
	s := NewInquiries(db, nil)
	product := models.Product{Name: "设备", SKU: "A", Model: "A-1", MOQ: 2, Units: "PCS\nSET", Specs: "黑\n白", Status: "published"}
	id, err := products.Save(ctx, product)
	if err != nil {
		t.Fatal(err)
	}
	product.ID = id
	product2 := product
	product2.ID = 0
	product2.SKU = "B"
	product2.Model = "B-1"
	second, err := products.Save(ctx, product2)
	if err != nil {
		t.Fatal(err)
	}
	change := BasketChange{Action: "add", Item: models.InquiryItem{ProductID: id, Revision: 1, Spec: "黑", Unit: "PCS", Quantity: 2}}
	apply := func() {
		t.Helper()
		if err := s.Change(ctx, "a", change); err != nil {
			t.Fatal(err)
		}
	}
	read := func() models.Basket {
		t.Helper()
		b, err := s.Basket(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, n := range []int{-1, 0, 1, 1000001} {
		change.Item.Quantity = n
		if s.Change(ctx, "a", change) == nil {
			t.Fatal("接受了错误数量", n)
		}
	}
	change.Item.Quantity = 2
	apply()
	old := read()
	apply()
	change.Item.Unit = "SET"
	apply()
	change.Item.Spec = "白"
	apply()
	change.Item.ProductID = second
	apply()
	b := read()
	if len(b.Items) != 4 || b.Items[0].Quantity != 4 {
		t.Fatalf("合并异常 %+v", b)
	}
	change = BasketChange{Action: "remove", Token: b.Token, Index: 1}
	apply()
	change.Action = "update"
	change.Token = read().Token
	change.Item.Quantity = 7
	change.Item.Unit = "PCS"
	apply()
	b = read()
	if len(b.Items) != 3 {
		t.Fatal(b)
	}
	in := models.Contact{Name: "客户", Email: "buyer@example.com", Message: "请报价"}
	if _, _, err = s.Submit(ctx, "a", old.Token, in); err == nil {
		t.Fatal("接受了旧版本")
	}
	if _, _, err = s.Submit(ctx, "b", b.Token, in); err == nil {
		t.Fatal("接受了其他会话的篮子")
	}
	s.enqueue = func(context.Context, *sql.Tx, int64) (int64, error) { return 0, errors.New("模拟队列写入失败") }
	if _, _, err = s.Submit(ctx, "a", b.Token, in); err == nil || read().Token != b.Token {
		t.Fatal("事务没有回滚")
	}
	s.enqueue = nil
	inquiry, created, err := s.Submit(ctx, "a", b.Token, in)
	if err != nil || !created {
		t.Fatal(err)
	}
	saved, err := s.Get(ctx, inquiry)
	if err != nil || len(saved.Items) != 3 || saved.Items[2].Unit != "PCS" || saved.Items[2].Quantity != 7 || saved.Items[1].Model != "B-1" || saved.MailState != "未启用" {
		t.Fatalf("快照错误 %+v %v", saved, err)
	}
	change = BasketChange{Action: "add", Item: models.InquiryItem{ProductID: id, Revision: 1, Spec: "白", Unit: "PCS", Quantity: 3}}
	apply()
	next := read()
	if again, created, err := s.Submit(ctx, "a", b.Token, in); err != nil || created || again != inquiry || read().Token != next.Token {
		t.Fatal("重放影响新询价篮")
	}
	product.Status = "offline"
	if _, err = products.Save(ctx, product); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Submit(ctx, "a", next.Token, in); err == nil || read().Token != next.Token {
		t.Fatal("接受已下架产品或丢失篮子")
	}
}
