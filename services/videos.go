package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Videos struct {
	DB          *sql.DB
	Dir, FFmpeg string
}
type Video struct {
	ID              int64
	Title, Filename string
	Published       bool
}

func (s *Videos) List(ctx context.Context) ([]Video, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT id,title,filename,published FROM videos ORDER BY id DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Video
	for rows.Next() {
		var v Video
		if e = rows.Scan(&v.ID, &v.Title, &v.Filename, &v.Published); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Videos) Find(ctx context.Context, id int64) (string, error) {
	var name string
	e := s.DB.QueryRowContext(ctx, "SELECT filename FROM videos WHERE id=? AND published", id).Scan(&name)
	if errors.Is(e, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return filepath.Join(s.Dir, filepath.Base(name)), e
}
func (s *Videos) Publish(ctx context.Context, id int64, on bool) error {
	r, e := s.DB.ExecContext(ctx, "UPDATE videos SET published=? WHERE id=?", on, id)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}
func (s *Videos) Upload(ctx context.Context, title string, fh *multipart.FileHeader) error {
	if fh == nil || fh.Size < 1 || fh.Size > 64<<20 || strings.TrimSpace(title) == "" || len(title) > 240 {
		return ValidationErrors{"video": "请填写标题并选择 64 MB 内的视频"}
	}
	src, e := fh.Open()
	if e != nil {
		return e
	}
	defer src.Close()
	if e = os.MkdirAll(s.Dir, 0700); e != nil {
		return e
	}
	tmp, e := os.CreateTemp(s.Dir, "input-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = io.Copy(tmp, src)
	if e = errors.Join(e, tmp.Close()); e != nil {
		return e
	}
	name := rand.Text() + ".mp4"
	dst := filepath.Join(s.Dir, name)
	worker, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(worker, s.FFmpeg, "-nostdin", "-v", "error", "-n", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpeg,mpegts", "-i", tmp.Name(), "-map", "0:v:0", "-map", "0:a:0?", "-vf", "scale=1280:720:force_original_aspect_ratio=decrease:force_divisible_by=2", "-c:v", "libx264", "-threads", "2", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-c:a", "aac", "-movflags", "+faststart", dst)
	if e = cmd.Run(); e != nil {
		os.Remove(dst)
		return ValidationErrors{"video": "转码失败，请检查视频格式及 FFmpeg 配置"}
	}
	_, e = s.DB.ExecContext(ctx, "INSERT INTO videos(title,filename,published) VALUES(?,?,0)", title, name)
	if e != nil {
		os.Remove(dst)
	}
	return e
}
