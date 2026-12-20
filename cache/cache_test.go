package cache_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/momochong0/wmcms/cache"
	"github.com/momochong0/wmcms/database"
)

func TestMemoryStoreSuite(t *testing.T) {
	runStoreSuite(t, cache.NewMemoryStore())
}

func TestFileStoreSuite(t *testing.T) {
	s, err := cache.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	runStoreSuite(t, s)
}

func TestSQLiteStoreSuite(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "cache.sqlite"))
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	defer db.Close()
	s, err := cache.NewSQLiteStore(db, "")
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	if s.Table() != "cache" {
		t.Fatalf("默认表名 = %q", s.Table())
	}
	runStoreSuite(t, s)
}

func runStoreSuite(t *testing.T, store cache.Store) {
	t.Helper()
	ctx := context.Background()

	if _, ok, err := store.Get(ctx, "missing"); err != nil || ok {
		t.Fatalf("缺失键应返回 (nil,false,nil): ok=%v err=%v", ok, err)
	}
	if err := store.Set(ctx, "k", []byte("v1"), 0); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, ok, err := store.Get(ctx, "k")
	if err != nil || !ok || string(got) != "v1" {
		t.Fatalf("Get: %q ok=%v err=%v", got, ok, err)
	}
	if err := store.Set(ctx, "k", []byte("v2"), 0); err != nil {
		t.Fatalf("Set overwrite: %v", err)
	}
	if got, _, _ := store.Get(ctx, "k"); string(got) != "v2" {
		t.Fatalf("覆盖失败: %q", got)
	}
	if n, err := store.Count(ctx); err != nil || n != 1 {
		t.Fatalf("Count: n=%d err=%v", n, err)
	}
	deleted, err := store.Delete(ctx, "k")
	if err != nil || !deleted {
		t.Fatalf("Delete: deleted=%v err=%v", deleted, err)
	}
	if deleted, _ := store.Delete(ctx, "k"); deleted {
		t.Fatalf("重复 Delete 应返回 false")
	}
	if _, ok, _ := store.Get(ctx, "k"); ok {
		t.Fatalf("删除后仍存在")
	}

	// 过期语义。
	if err := store.Set(ctx, "short", []byte("x"), 30*time.Millisecond); err != nil {
		t.Fatalf("Set short: %v", err)
	}
	if _, ok, _ := store.Get(ctx, "short"); !ok {
		t.Fatalf("未过期前应命中")
	}
	time.Sleep(60 * time.Millisecond)
	if _, ok, _ := store.Get(ctx, "short"); ok {
		t.Fatalf("过期后不应命中")
	}

	// 原子递增。
	for i := 0; i < 3; i++ {
		if _, err := store.Increment(ctx, "counter", 2, 0); err != nil {
			t.Fatalf("Increment: %v", err)
		}
	}
	n, err := store.Increment(ctx, "counter", 1, 0)
	if err != nil || n != 7 {
		t.Fatalf("Increment 结果 = %d, err=%v", n, err)
	}
	raw, ok, _ := store.Get(ctx, "counter")
	if !ok || string(raw) != "7" {
		t.Fatalf("递增后的值 = %q ok=%v", raw, ok)
	}
	// 过期计数键重置。
	if err := store.Set(ctx, "exp-counter", []byte("100"), 30*time.Millisecond); err != nil {
		t.Fatalf("Set exp-counter: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if n, err := store.Increment(ctx, "exp-counter", 1, 0); err != nil || n != 1 {
		t.Fatalf("过期计数应重置为 1: n=%d err=%v", n, err)
	}

	// Flush。
	if err := store.Set(ctx, "a", []byte("1"), 0); err != nil {
		t.Fatal(err)
	}
	if err := store.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if n, err := store.Count(ctx); err != nil || n != 0 {
		t.Fatalf("Flush 后 Count: n=%d err=%v", n, err)
	}
}

func TestManagerSerializationAndPrefix(t *testing.T) {
	ctx := context.Background()
	m := cache.NewManager(cache.NewMemoryStore(), "memory", "app:", time.Minute)

	type item struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	if err := m.Set(ctx, "obj", item{Name: "x", N: 3}); err != nil {
		t.Fatalf("Set obj: %v", err)
	}
	var got item
	ok, err := m.Get(ctx, "obj", &got)
	if err != nil || !ok || got.Name != "x" || got.N != 3 {
		t.Fatalf("Get obj: %+v ok=%v err=%v", got, ok, err)
	}
	if s, ok, _ := m.GetString(ctx, "obj"); ok || s != "" {
		// 字符串反序列化对象应报错而不是命中。
		t.Fatalf("GetString 对对象应返回错误")
	}

	if err := m.Set(ctx, "str", "hello"); err != nil {
		t.Fatal(err)
	}
	if s, ok, err := m.GetString(ctx, "str"); err != nil || !ok || s != "hello" {
		t.Fatalf("GetString: %q ok=%v err=%v", s, ok, err)
	}
	if ok, err := m.Has(ctx, "str"); err != nil || !ok {
		t.Fatalf("Has: ok=%v err=%v", ok, err)
	}

	// 前缀隔离。
	other := cache.NewManager(m.Store(), "memory", "other:", time.Minute)
	if ok, _ := other.Has(ctx, "str"); ok {
		t.Fatalf("不同前缀不应互相命中")
	}

	// Forever / Forget。
	if err := m.Forever(ctx, "forever", "v"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.Has(ctx, "forever"); !ok {
		t.Fatalf("Forever 应可读取")
	}
	if deleted, err := m.Forget(ctx, "forever"); err != nil || !deleted {
		t.Fatalf("Forget: %v %v", deleted, err)
	}

	// Increment 与 Get 兼容。
	if n, err := m.Increment(ctx, "hits", 5); err != nil || n != 5 {
		t.Fatalf("Increment: %d %v", n, err)
	}
	var hits int64
	if ok, err := m.Get(ctx, "hits", &hits); err != nil || !ok || hits != 5 {
		t.Fatalf("读取递增结果: %d ok=%v err=%v", hits, ok, err)
	}

	// 无效 dest 类型应返回错误。
	if _, err := m.Get(ctx, "hits", &[]string{}); err == nil {
		t.Fatalf("错误类型反序列化应报错")
	}

	// Flush 清空。
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := m.Count(ctx); n != 0 {
		t.Fatalf("Flush 后仍有 %d 条", n)
	}
}

func TestRemember(t *testing.T) {
	ctx := context.Background()
	m := cache.NewManager(cache.NewMemoryStore(), "memory", "", time.Minute)
	calls := 0
	fn := func(ctx context.Context) (string, error) {
		calls++
		if calls == 1 {
			return "first", nil
		}
		return "later", nil
	}
	got, err := cache.Remember(ctx, m, "key", time.Minute, fn)
	if err != nil || got != "first" {
		t.Fatalf("Remember 首次: %q err=%v", got, err)
	}
	got, err = cache.Remember(ctx, m, "key", time.Minute, fn)
	if err != nil || got != "first" || calls != 1 {
		t.Fatalf("Remember 命中: %q calls=%d err=%v", got, calls, err)
	}

	// 错误不缓存。
	boom := errors.New("boom")
	badFn := func(ctx context.Context) (int, error) { return 0, boom }
	if _, err := cache.Remember(ctx, m, "bad", time.Minute, badFn); !errors.Is(err, boom) {
		t.Fatalf("Remember 错误应原样返回: %v", err)
	}
	if ok, _ := m.Has(ctx, "bad"); ok {
		t.Fatalf("错误结果不应写入缓存")
	}
}

func TestOpenDrivers(t *testing.T) {
	ctx := context.Background()
	m, err := cache.Open(cache.Config{Driver: "memory", Prefix: "p:", DefaultTTL: time.Minute}, nil)
	if err != nil {
		t.Fatalf("Open memory: %v", err)
	}
	if m.Driver() != "memory" || m.Prefix() != "p:" || m.DefaultTTL() != time.Minute {
		t.Fatalf("Manager 配置异常: %+v", m)
	}
	if err := m.Set(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.Has(ctx, "k"); !ok {
		t.Fatalf("默认 TTL 下应命中")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	fm, err := cache.Open(cache.Config{Driver: "file", FileDir: t.TempDir()}, nil)
	if err != nil {
		t.Fatalf("Open file: %v", err)
	}
	if err := fm.Set(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}

	// 文件驱动跨实例持久化。
	dir := filepath.Dir(".")
	_ = dir
	db, err := database.Open(filepath.Join(t.TempDir(), "c.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dm, err := cache.Open(cache.Config{Driver: "database", Table: "cache"}, db)
	if err != nil {
		t.Fatalf("Open database: %v", err)
	}
	if err := dm.Set(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	// 同数据库再建一个实例应命中同一键。
	dm2, err := cache.Open(cache.Config{Driver: "database"}, db)
	if err != nil {
		t.Fatalf("Open database 2: %v", err)
	}
	if s, ok, err := dm2.GetString(ctx, "k"); err != nil || !ok || s != "v" {
		t.Fatalf("跨实例读取: %q ok=%v err=%v", s, ok, err)
	}

	if _, err := cache.Open(cache.Config{Driver: "database"}, nil); err == nil {
		t.Fatalf("database 驱动缺少连接应报错")
	}
	if _, err := cache.Open(cache.Config{Driver: "redis"}, nil); err == nil {
		t.Fatalf("未知驱动应报错")
	}
}

func TestSQLitePurgeExpired(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(filepath.Join(t.TempDir(), "p.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := cache.NewSQLiteStore(db, "cache_test_table")
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	if s.Table() != "cache_test_table" {
		t.Fatalf("自定义表名 = %q", s.Table())
	}
	if err := s.Set(ctx, "exp", []byte("x"), 25*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "keep", []byte("y"), 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if n, err := s.PurgeExpired(ctx); err != nil || n != 1 {
		t.Fatalf("PurgeExpired: n=%d err=%v", n, err)
	}
	if n, _ := s.Count(ctx); n != 1 {
		t.Fatalf("清理后 Count = %d", n)
	}
	if _, err := cache.NewSQLiteStore(db, "bad table"); err == nil {
		t.Fatalf("非法表名应报错")
	}
}

func TestFileStorePersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s1, err := cache.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.Set(ctx, "persist", []byte("yes"), 0); err != nil {
		t.Fatal(err)
	}
	s2, err := cache.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, ok, err := s2.Get(ctx, "persist")
	if err != nil || !ok || string(raw) != "yes" {
		t.Fatalf("文件缓存应跨实例: %q ok=%v err=%v", raw, ok, err)
	}
	if s2.Dir() != dir {
		t.Fatalf("Dir = %q", s2.Dir())
	}
}
