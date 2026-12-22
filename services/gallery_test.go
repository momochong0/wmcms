package services

import (
	"context"
	"github.com/momochong0/wmcms/models"
	"testing"
)

func TestOrderedGallery(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	s := NewProducts(db)
	if _, err := db.Exec("INSERT INTO media(filename,original_name,mime,created_at) VALUES('a.jpg','a','image/jpeg',1),('b.jpg','b','image/jpeg',1)"); err != nil {
		t.Fatal(err)
	}
	p := models.Product{Name: "样机", Model: "P", SKU: "G", Units: "件", MOQ: 1, Status: "published"}
	p.Gallery = "2,1"
	id, err := s.Save(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.Get(ctx, id, true)
	if err != nil || len(p.Images) != 2 || p.Images[0] != "b.jpg" {
		t.Fatal(p, err)
	}
	p.Gallery = "2,2"
	if _, err = s.Save(ctx, p); err == nil {
		t.Fatal("重复图片被接受")
	}
	if _, err = db.Exec("DELETE FROM media WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	p, err = s.Get(ctx, id, true)
	if err != nil || len(p.Images) != 1 || p.Images[0] != "a.jpg" {
		t.Fatal(p, err)
	}
}
