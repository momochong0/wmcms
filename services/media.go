package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/momochong0/wmcms/models"
)

// allowedImageTypes 是媒体库允许的图片类型（按内容嗅探得到的 MIME 判定）。
var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// Media 提供图片上传、查询、删除与本地存储。
type Media struct {
	db       *sql.DB
	dir      string
	maxBytes int64
	maxMB    int
}

// NewMedia 创建媒体服务。dir 为上传文件的存储目录，maxMB 为单文件大小上限（MB）。
func NewMedia(db *sql.DB, dir string, maxMB int) *Media {
	if maxMB < 1 {
		maxMB = 5
	}
	return &Media{db: db, dir: dir, maxBytes: int64(maxMB) << 20, maxMB: maxMB}
}

// Dir 返回上传目录。
func (s *Media) Dir() string { return s.dir }

// MaxMB 返回单文件大小上限（MB）。
func (s *Media) MaxMB() int { return s.maxMB }

// Path 返回媒体文件的磁盘路径（调用方需先校验 filename 合法性）。
func (s *Media) Path(filename string) string { return filepath.Join(s.dir, filename) }

const mediaColumns = `id, filename, original_name, mime, size, uploaded_by, created_at`

func scanMedia(sc interface{ Scan(dest ...any) error }) (*models.Media, error) {
	var m models.Media
	var uploadedBy sql.NullInt64
	var created int64
	if err := sc.Scan(&m.ID, &m.Filename, &m.OriginalName, &m.Mime, &m.Size, &uploadedBy, &created); err != nil {
		return nil, err
	}
	if uploadedBy.Valid {
		m.UploadedBy = ptrInt64(uploadedBy.Int64)
	}
	m.CreatedAt = timeFromUnix(created)
	return &m, nil
}

// List 返回全部媒体（最新上传的在前）。
func (s *Media) List(ctx context.Context) ([]models.Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaColumns+` FROM media ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Media, 0)
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// GetByID 按 ID 查询媒体。
func (s *Media) GetByID(ctx context.Context, id int64) (*models.Media, error) {
	m, err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaColumns+` FROM media WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

// FindByFilename 按文件名查询媒体。
func (s *Media) FindByFilename(ctx context.Context, filename string) (*models.Media, error) {
	m, err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaColumns+` FROM media WHERE filename = ?`, filename))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

// Count 返回媒体总数。
func (s *Media) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media`).Scan(&n)
	return n, err
}

// Store 校验并保存上传的图片，返回媒体记录。
// 只接受通过内容嗅探确认为 JPG/PNG/GIF/WebP 的文件，文件名由服务端随机生成。
func (s *Media) Store(ctx context.Context, fh *multipart.FileHeader, uploadedBy int64) (*models.Media, error) {
	errs := ValidationErrors{}
	if fh == nil {
		errs.Add("file", "请选择要上传的图片文件")
		return nil, errs
	}
	if fh.Size <= 0 {
		errs.Add("file", "文件内容为空")
		return nil, errs
	}
	if fh.Size > s.maxBytes {
		errs.Add("file", fmt.Sprintf("图片大小不能超过 %d MB", s.maxMB))
		return nil, errs
	}
	f, err := fh.Open()
	if err != nil {
		return nil, fmt.Errorf("打开上传文件失败: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, s.maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取上传文件失败: %w", err)
	}
	if int64(len(data)) > s.maxBytes {
		errs.Add("file", fmt.Sprintf("图片大小不能超过 %d MB", s.maxMB))
		return nil, errs
	}
	mimeType := http.DetectContentType(data)
	ext, ok := allowedImageTypes[mimeType]
	if !ok {
		errs.Add("file", "仅支持 JPG、PNG、GIF、WebP 格式的图片")
		return nil, errs
	}
	filename, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	filename += ext
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建上传目录失败: %w", err)
	}
	full := filepath.Join(s.dir, filename)
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return nil, fmt.Errorf("保存上传文件失败: %w", err)
	}
	original := filepath.Base(strings.ReplaceAll(fh.Filename, `\`, "/"))
	if original == "." || original == "/" || original == "" {
		original = "upload" + ext
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO media(filename, original_name, mime, size, uploaded_by, created_at) VALUES(?,?,?,?,?,?)`,
		filename, original, mimeType, len(data), uploadedBy, time.Now().Unix())
	if err != nil {
		_ = os.Remove(full)
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetByID(ctx, id)
}

// Delete 删除媒体记录与对应文件。
func (s *Media) Delete(ctx context.Context, id int64) error {
	m, err := s.GetByID(ctx, id)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM media WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := os.Remove(s.Path(m.Filename)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除媒体文件失败: %w", err)
	}
	return nil
}

// mediaFilePattern 匹配服务端随机生成的媒体文件名（32 位十六进制 + 允许的扩展名）。
var mediaFilePattern = regexp.MustCompile(`^[a-f0-9]{32}\.(jpg|png|gif|webp)$`)

// MediaPruneResult 是媒体清理结果。
type MediaPruneResult struct {
	OrphanFiles  int // 磁盘上未被媒体表登记的孤立文件数
	RemovedFiles int // 实际删除的孤立文件数（dryRun 时为 0）
	MissingFiles int // 媒体表记录对应磁盘文件缺失的数量
}

// Prune 清理上传目录中未被媒体表登记的孤立图片文件，并统计磁盘文件缺失的媒体记录。
// dryRun 为 true 时只统计不删除。
func (s *Media) Prune(ctx context.Context, dryRun bool) (MediaPruneResult, error) {
	var res MediaPruneResult
	rows, err := s.db.QueryContext(ctx, `SELECT filename FROM media`)
	if err != nil {
		return res, err
	}
	known := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return res, err
		}
		known[name] = true
		if _, err := os.Stat(filepath.Join(s.dir, name)); errors.Is(err, os.ErrNotExist) {
			res.MissingFiles++
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, err
	}
	rows.Close()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return res, nil
		}
		return res, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !mediaFilePattern.MatchString(name) || known[name] {
			continue
		}
		res.OrphanFiles++
		if dryRun {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return res, fmt.Errorf("删除孤立媒体文件 %s 失败: %w", name, err)
		}
		res.RemovedFiles++
	}
	return res, nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
