package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// 复制到新建的站点目录。最后写入完成标记，防止误用中断的快照。
func copySiteTree(src, dst string) error {
	abs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	to, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	rel, e := filepath.Rel(abs, to)
	if e == nil && (rel == "." || filepath.IsLocal(rel)) {
		return errors.New("备份目标不得位于源目录内")
	}
	return filepath.WalkDir(abs, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(abs, path)
		if e != nil {
			return e
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("不支持链接或特殊文件 %s", rel)
		}
		return copySiteFile(path, target)
	})
}
func copySiteFile(src, dst string) error {
	f, e := os.Open(src)
	if e != nil {
		return e
	}
	defer f.Close()
	out, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, f)
	return errors.Join(e, out.Close())
}
func (s *Backups) Site(ctx context.Context, base, uploads, dst string) error {
	if err := os.Mkdir(dst, 0700); err != nil {
		return err
	}
	if err := snapshot(ctx, s.db, filepath.Join(dst, "site.sqlite")); err != nil {
		return err
	}
	for name, src := range map[string]string{"config": filepath.Join(base, "config"), "resources": filepath.Join(base, "resources"), "uploads": uploads} {
		if name == "uploads" {
			if _, err := os.Stat(src); os.IsNotExist(err) {
				if err = os.Mkdir(filepath.Join(dst, name), 0700); err != nil {
					return err
				}
				continue
			}
		}
		if e := copySiteTree(src, filepath.Join(dst, name)); e != nil {
			return e
		}
	}
	return os.WriteFile(filepath.Join(dst, "COMPLETE"), []byte("wmcms-v1"), 0600)
}
func RestoreSite(ctx context.Context, src, dst string) error {
	mark, e := os.ReadFile(filepath.Join(src, "COMPLETE"))
	if e != nil || string(mark) != "wmcms-v1" {
		return errors.New("站点备份不完整")
	}
	if err := os.Mkdir(dst, 0700); err != nil {
		return err
	}
	if err := RestoreSnapshot(ctx, filepath.Join(src, "site.sqlite"), filepath.Join(dst, "site.sqlite")); err != nil {
		return err
	}
	for _, name := range []string{"config", "resources", "uploads"} {
		if err := copySiteTree(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dst, "COMPLETE"), []byte("wmcms-v1"), 0600)
}
