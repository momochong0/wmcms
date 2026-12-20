package cache

import (
	"context"
	"strconv"
	"sync"
	"time"
)

type memItem struct {
	value     []byte
	expiresAt time.Time // 零值表示永不过期
}

func (it memItem) expired(now time.Time) bool {
	return !it.expiresAt.IsZero() && !now.Before(it.expiresAt)
}

// MemoryStore 是单进程内存缓存驱动。
type MemoryStore struct {
	mu    sync.RWMutex
	items map[string]memItem
	now   func() time.Time
}

// NewMemoryStore 创建内存缓存。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{items: make(map[string]memItem), now: time.Now}
}

func (s *MemoryStore) clock() time.Time {
	if s.now == nil {
		return time.Now()
	}
	return s.now()
}

func (s *MemoryStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	s.mu.RLock()
	it, ok := s.items[key]
	s.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}
	if it.expired(s.clock()) {
		s.mu.Lock()
		if cur, exists := s.items[key]; exists && cur.expired(s.clock()) {
			delete(s.items, key)
		}
		s.mu.Unlock()
		return nil, false, nil
	}
	return append([]byte(nil), it.value...), true, nil
}

func (s *MemoryStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var exp time.Time
	if ttl > 0 {
		exp = s.clock().Add(ttl)
	}
	s.mu.Lock()
	s.items[key] = memItem{value: append([]byte(nil), value...), expiresAt: exp}
	s.mu.Unlock()
	return nil
}

func (s *MemoryStore) Delete(ctx context.Context, key string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[key]
	if !ok {
		return false, nil
	}
	delete(s.items, key)
	if it.expired(s.clock()) {
		return false, nil
	}
	return true, nil
}

func (s *MemoryStore) Flush(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	s.items = make(map[string]memItem)
	s.mu.Unlock()
	return nil
}

func (s *MemoryStore) Increment(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	var cur int64
	if it, ok := s.items[key]; ok {
		if it.expired(now) {
			delete(s.items, key)
		} else if n, err := strconv.ParseInt(string(it.value), 10, 64); err == nil {
			cur = n
		}
	}
	next := cur + delta
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	s.items[key] = memItem{value: []byte(strconv.FormatInt(next, 10)), expiresAt: exp}
	return next, nil
}

func (s *MemoryStore) Count(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, it := range s.items {
		if it.expired(now) {
			delete(s.items, k)
		}
	}
	return len(s.items), nil
}

func (s *MemoryStore) Close() error { return nil }
