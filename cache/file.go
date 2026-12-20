package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type fileRecord struct {
	Key       string `json:"key"`
	Value     []byte `json:"value"`
	ExpiresAt int64  `json:"expires_at,omitempty"` // UnixNano；0 表示永不过期
}

// FileStore 是基于本地文件的缓存驱动，适合单机多进程共享。
type FileStore struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

// NewFileStore 创建文件缓存；目录不存在时自动创建。
func NewFileStore(dir string) (*FileStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("cache: 文件缓存目录不能为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("cache: 创建缓存目录失败: %w", err)
	}
	return &FileStore{dir: dir, now: time.Now}, nil
}

// Dir 返回缓存目录。
func (s *FileStore) Dir() string { return s.dir }

func (s *FileStore) clock() time.Time {
	if s.now == nil {
		return time.Now()
	}
	return s.now()
}

func (s *FileStore) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:])+".cache")
}

func (s *FileStore) read(key string) (fileRecord, bool, error) {
	raw, err := os.ReadFile(s.path(key))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fileRecord{}, false, nil
		}
		return fileRecord{}, false, err
	}
	var rec fileRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		// 损坏的缓存文件视为未命中并清理。
		_ = os.Remove(s.path(key))
		return fileRecord{}, false, nil
	}
	if rec.ExpiresAt > 0 && s.clock().UnixNano() >= rec.ExpiresAt {
		_ = os.Remove(s.path(key))
		return fileRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *FileStore) write(key string, rec fileRecord) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	target := s.path(key)
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		// Windows 下目标存在时 Rename 可能失败，退回覆盖写。
		if werr := os.WriteFile(target, raw, 0o644); werr != nil {
			return err
		}
	}
	return nil
}

func (s *FileStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok, err := s.read(key)
	if err != nil || !ok {
		return nil, false, err
	}
	return append([]byte(nil), rec.Value...), true, nil
}

func (s *FileStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rec := fileRecord{Key: key, Value: append([]byte(nil), value...)}
	if ttl > 0 {
		rec.ExpiresAt = s.clock().Add(ttl).UnixNano()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(key, rec)
}

func (s *FileStore) Delete(ctx context.Context, key string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok, err := s.read(key)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	if err := os.Remove(s.path(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

func (s *FileStore) Flush(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var firstErr error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".cache") {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *FileStore) Increment(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var cur int64
	if rec, ok, err := s.read(key); err != nil {
		return 0, err
	} else if ok {
		if n, perr := strconv.ParseInt(string(rec.Value), 10, 64); perr == nil {
			cur = n
		}
	}
	next := cur + delta
	rec := fileRecord{Key: key, Value: []byte(strconv.FormatInt(next, 10))}
	if ttl > 0 {
		rec.ExpiresAt = s.clock().Add(ttl).UnixNano()
	}
	if err := s.write(key, rec); err != nil {
		return 0, err
	}
	return next, nil
}

func (s *FileStore) Count(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".cache") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var rec fileRecord
		if json.Unmarshal(raw, &rec) != nil {
			continue
		}
		if rec.ExpiresAt > 0 && s.clock().UnixNano() >= rec.ExpiresAt {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
			continue
		}
		n++
	}
	return n, nil
}

func (s *FileStore) Close() error { return nil }
