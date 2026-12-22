package services

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSiteBackupRestore(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"resources", "config", "uploads"} {
		if e := os.Mkdir(filepath.Join(root, n), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(root, n, "test"), []byte(n), 0600); e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	s := NewBackups(newQueueTestDB(t), root, 1)
	now := time.Now()
	for range 2 {
		if _, err := s.DailySite(ctx, root, filepath.Join(root, "uploads"), filepath.Join(root, "daily"), filepath.Join(root, "mirror"), now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "mirror", "wmcms-site-"+now.Format("2006-01-02"), "COMPLETE")); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "bundle")
	dst := filepath.Join(root, "restore")
	if e := s.Site(ctx, root, filepath.Join(root, "uploads"), src); e != nil {
		t.Fatal(e)
	}
	if e := RestoreSite(ctx, src, dst); e != nil {
		t.Fatal(e)
	}
	if RestoreSite(ctx, src, dst) == nil {
		t.Fatal("不能覆盖已有站点")
	}
	for _, n := range []string{"resources", "config", "uploads"} {
		if b, e := os.ReadFile(filepath.Join(dst, n, "test")); e != nil || string(b) != n {
			t.Fatal(n, e)
		}
	}
}
