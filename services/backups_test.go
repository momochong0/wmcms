package services

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupsRestoreAndMaintenance(t *testing.T) {
	db := newQueueTestDB(t)
	ctx := context.Background()
	dir := t.TempDir()
	s := NewBackups(db, dir, 1)
	now := time.Now()
	if _, err := db.Exec("INSERT INTO inquiry_baskets VALUES('old','one','[]',1),('new','two','[]',?)", now.Unix()); err != nil {
		t.Fatal(err)
	}
	q := NewQueue(db, nil, QueueConfig{})
	id, err := q.Dispatch(ctx, "inquiry.notify", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE jobs SET reserved_at=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err = NewInquiries(db, nil).Maintain(ctx, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	if stats, err := q.Stats(ctx); err != nil || stats.Pending != 1 {
		t.Fatal(stats, err)
	}
	path, err := s.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "恢复.sqlite")
	if err = RestoreSnapshot(ctx, path, dst); err != nil {
		t.Fatal(err)
	}
	if RestoreSnapshot(ctx, path, dst) == nil {
		t.Fatal("不能覆盖已有文件")
	}
	copyDB, err := openSnapshot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var n int
	if err = copyDB.QueryRow("SELECT count(*) FROM inquiry_baskets").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for _, day := range []time.Time{now, now, now.AddDate(0, 0, 1)} {
		if _, err = s.Daily(ctx, day); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(filepath.Join(dir, now.Format("daily-2006-01-02.sqlite"))); !os.IsNotExist(err) {
		t.Fatal("过期备份未清理")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
