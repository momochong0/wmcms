package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Backups 使用 SQLite 一致性快照，恢复只能写入新文件。
type Backups struct {
	db   *sql.DB
	dir  string
	days int
}

func NewBackups(db *sql.DB, dir string, days int) *Backups { return &Backups{db, dir, max(days, 1)} }
func openSnapshot(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=ro&immutable=1"}
	return sql.Open("sqlite", u.String())
}
func verifySnapshot(ctx context.Context, path string) error {
	db, err := openSnapshot(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err = db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("数据库完整性检查失败")
	}
	var count int
	return db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&count)
}
func snapshot(ctx context.Context, db *sql.DB, target string) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".wmcms-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Close(); err != nil {
		return err
	}
	if _, err = db.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return err
	}
	if err = verifySnapshot(ctx, tmp); err != nil {
		return err
	}
	// 同目录硬链接原子发布，目标已存在时不会覆盖。
	return os.Link(tmp, target)
}
func (s *Backups) Create(ctx context.Context) (string, error) {
	path := filepath.Join(s.dir, "manual-"+time.Now().Format("20060102-150405")+"-"+rand.Text()+".sqlite")
	return path, snapshot(ctx, s.db, path)
}
func (s *Backups) Daily(ctx context.Context, now time.Time) (string, error) {
	const layout = "daily-2006-01-02.sqlite"
	path := filepath.Join(s.dir, now.Format(layout))
	if _, err := os.Stat(path); err == nil {
		return "今日快照已存在", nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := snapshot(ctx, s.db, path); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return "", err
	}
	cutoff := now.AddDate(0, 0, 1-s.days).Format(layout)
	for _, entry := range entries {
		if _, err = time.Parse(layout, entry.Name()); err == nil && entry.Type().IsRegular() && entry.Name() < cutoff {
			if err = os.Remove(filepath.Join(s.dir, entry.Name())); err != nil {
				return "", err
			}
		}
	}
	return fmt.Sprintf("已备份至 %s", path), nil
}
func RestoreSnapshot(ctx context.Context, src, dst string) error {
	if err := verifySnapshot(ctx, src); err != nil {
		return err
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(dst + suffix); !errors.Is(err, os.ErrNotExist) {
			return errors.New("恢复路径已占用或不可访问")
		}
	}
	db, err := openSnapshot(src)
	if err != nil {
		return err
	}
	defer db.Close()
	return snapshot(ctx, db, dst)
}
