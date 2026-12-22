package database_test

import (
	"context"
	"errors"
	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
	"github.com/momochong0/wmcms/services"
	"testing"
)

func TestSingleStoreUpgrade(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	all := migrations.All()
	if _, e := database.Migrate(ctx, db, all[:10]); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("INSERT INTO storefronts VALUES (1,'old','Old','zh',0),(2,'main','Main','en',1),(3,'other','Other','fr',1);INSERT INTO layouts VALUES(3,'home','Other','[]',1)"); e != nil {
		t.Fatal(e)
	}
	if _, e := database.Migrate(ctx, db, all); e != nil {
		t.Fatal(e)
	}
	p := services.NewProducts(db)
	v, e := p.PrimaryStore(ctx)
	if e != nil || v.ID != 2 {
		t.Fatal(v, e)
	}
	if _, _, e = p.StorePage(ctx, "other", "home"); !errors.Is(e, services.ErrNotFound) {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO storefronts VALUES(4,'new','New','fr',1)"); e == nil {
		t.Fatal("不能增加第二个站点")
	}
	if _, e = database.Rollback(ctx, db, all, 1); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = db.QueryRow("SELECT count(*) FROM storefronts").Scan(&n); e != nil || n != 3 {
		t.Fatal(n, e)
	}
}
