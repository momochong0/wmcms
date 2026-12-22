package database_test

import (
	"context"
	"testing"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
)

// 模拟既有站点分批升级，再单独回滚目录和跟进迁移。
func TestUpgradeExistingInquiries(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	all := migrations.All()
	if _, err := database.Migrate(ctx, db, all[:6]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO inquiries(owner,token,name,email,company,country,message,items,created_at) VALUES('owner','request','客户','buyer@example.org','','','历史询盘','[]',1)`); err != nil {
		t.Fatal(err)
	}
	if applied, err := database.Migrate(ctx, db, all[:7]); err != nil || len(applied) != 1 {
		t.Fatal(applied, err)
	}
	var text string
	if err := db.QueryRow("SELECT message||source||campaign FROM inquiries WHERE id=1").Scan(&text); err != nil || text != "历史询盘" {
		t.Fatal(text, err)
	}
	if rolled, err := database.Rollback(ctx, db, all[:7], 1); err != nil || len(rolled) != 1 {
		t.Fatal(rolled, err)
	}
	if err := db.QueryRow("SELECT message FROM inquiries WHERE id=1").Scan(&text); err != nil || text != "历史询盘" {
		t.Fatal(text, err)
	}
}
