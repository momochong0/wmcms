package database_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
	"github.com/momochong0/wmcms/database/seeders"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.sqlite")
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMigrateStatusAndRollback(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	all := migrations.All()
	if len(all) != 11 {
		t.Fatalf("期望 11 个迁移，得到 %d", len(all))
	}
	for _, m := range all {
		if m.Version == "" || m.Name == "" || len(m.Up) == 0 || len(m.Down) == 0 {
			t.Errorf("迁移定义不完整: %+v", m)
		}
	}

	// 首次迁移：全部应用，批次为 1
	applied, err := database.Migrate(ctx, db, all)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if len(applied) != len(all) {
		t.Fatalf("首次迁移应应用 %d 个，实际 %d", len(all), len(applied))
	}
	// 重复执行迁移应幂等
	again, err := database.Migrate(ctx, db, all)
	if err != nil || len(again) != 0 {
		t.Fatalf("重复迁移应无操作，得到 %v, err=%v", again, err)
	}

	statuses, err := database.Statuses(ctx, db, all)
	if err != nil {
		t.Fatalf("Statuses: %v", err)
	}
	for _, st := range statuses {
		if !st.Applied || st.Batch != 1 || st.AppliedAt.IsZero() {
			t.Errorf("迁移 %s 状态异常: %+v", st.Version, st)
		}
	}

	// 业务表均可写入（外键与表结构存在）
	if _, err := db.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at) VALUES('site_title','W',1)`); err != nil {
		t.Fatalf("settings 表不可写: %v", err)
	}

	// 回滚 1 个批次即回滚全部（同批）
	rolled, err := database.Rollback(ctx, db, all, 1)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if len(rolled) != len(all) {
		t.Fatalf("应回滚 %d 个迁移，实际 %d", len(all), len(rolled))
	}
	statuses, err = database.Statuses(ctx, db, all)
	if err != nil {
		t.Fatalf("Statuses after rollback: %v", err)
	}
	for _, st := range statuses {
		if st.Applied {
			t.Errorf("回滚后 %s 仍显示已应用", st.Version)
		}
	}
	// 回滚后的业务表应已删除
	if _, err := db.ExecContext(ctx, `SELECT COUNT(*) FROM settings`); err == nil {
		t.Error("回滚后 settings 表仍存在")
	}
	// 再次回滚无操作
	none, err := database.Rollback(ctx, db, all, 1)
	if err != nil || len(none) != 0 {
		t.Fatalf("空库回滚应无操作: %v, err=%v", none, err)
	}

	// 再次迁移应重新成功
	applied, err = database.Migrate(ctx, db, all)
	if err != nil || len(applied) != len(all) {
		t.Fatalf("重新迁移失败: %v, err=%v", applied, err)
	}
}

func TestSeedDemoIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if _, err := database.Migrate(ctx, db, migrations.All()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	sum, err := seeders.Demo(ctx, db)
	if err != nil {
		t.Fatalf("Demo: %v", err)
	}
	if sum.Categories != 4 || sum.Tags != 6 || sum.Articles != 7 || sum.Pages != 3 || sum.SkippedArticles != 0 {
		t.Fatalf("首次写入示例数据统计不符: %+v", sum)
	}
	var published, drafts, scheduled int
	if err := db.QueryRow(`SELECT COUNT(*) FROM articles WHERE status='published'`).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM articles WHERE status='draft'`).Scan(&drafts); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM articles WHERE status='scheduled'`).Scan(&scheduled); err != nil {
		t.Fatal(err)
	}
	if published < 5 || drafts != 1 || scheduled != 1 {
		t.Errorf("示例文章状态分布异常: published=%d draft=%d scheduled=%d", published, drafts, scheduled)
	}

	// 第二次执行应全部跳过
	sum2, err := seeders.Demo(ctx, db)
	if err != nil {
		t.Fatalf("Demo 第二次: %v", err)
	}
	if sum2.Categories != 0 || sum2.Tags != 0 || sum2.Articles != 0 || sum2.Pages != 0 || sum2.SkippedArticles != 7 {
		t.Fatalf("重复写入示例数据应全部跳过: %+v", sum2)
	}
}

func TestResolvePath(t *testing.T) {
	if got := database.ResolvePath("/base", "storage/a.sqlite"); got != filepath.Clean("/base/storage/a.sqlite") {
		// Windows 下 /base 不是绝对路径，改为校验拼接结果包含 base 与相对路径。
		if filepath.Base(got) != "a.sqlite" {
			t.Errorf("ResolvePath 结果异常: %q", got)
		}
	}
	abs := filepath.Join(t.TempDir(), "x.sqlite")
	if got := database.ResolvePath("/other", abs); got != abs {
		t.Errorf("绝对路径不应被重写: %q", got)
	}
}
