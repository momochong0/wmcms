package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
)

func newQueueTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "queue.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(context.Background(), db, migrations.All()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestQueueSuccessAndEmpty(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	q := NewQueue(db, nil, QueueConfig{Name: "default", MaxAttempts: 3, RetryDelay: 10 * time.Second})

	// 空队列
	res, err := q.WorkOnce(ctx)
	if err != nil || res.Processed {
		t.Fatalf("空队列应返回 Processed=false: %+v, %v", res, err)
	}

	var gotID int64
	q.Register("demo.ok", func(_ context.Context, payload json.RawMessage) error {
		var p struct {
			ArticleID int64 `json:"article_id"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		gotID = p.ArticleID
		return nil
	})
	id, err := q.Dispatch(ctx, "demo.ok", map[string]any{"article_id": 42})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	res, err = q.WorkOnce(ctx)
	if err != nil {
		t.Fatalf("WorkOnce: %v", err)
	}
	if !res.Processed || res.JobID != id || res.Job != "demo.ok" || res.Err != nil || res.Failed {
		t.Fatalf("处理结果异常: %+v", res)
	}
	if gotID != 42 {
		t.Errorf("处理器收到 payload article_id=%d, want 42", gotID)
	}
	// 成功后被删除
	stats, err := q.Stats(ctx)
	if err != nil || stats.Total != 0 {
		t.Errorf("成功后任务应被删除: %+v, %v", stats, err)
	}
}

func TestQueueRetryBackoffAndFailure(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	now := time.Unix(1_700_000_000, 0)
	q := NewQueue(db, nil, QueueConfig{Name: "default", MaxAttempts: 3, RetryDelay: 10 * time.Second})
	q.SetClock(func() time.Time { return now })

	attempts := 0
	q.Register("demo.fail", func(context.Context, json.RawMessage) error {
		attempts++
		return errors.New("boom")
	})
	// 未注册的处理器同样走失败流程
	id, err := q.Dispatch(ctx, "demo.fail", nil)
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	// 第 1 次失败：安排 10s 后重试
	res, err := q.WorkOnce(ctx)
	if err != nil || !res.Processed || res.Err == nil || res.Failed {
		t.Fatalf("第 1 次失败结果异常: %+v, %v", res, err)
	}
	if res, err := q.WorkOnce(ctx); err != nil || res.Processed {
		t.Fatalf("退避期内不应被领取: %+v, %v", res, err)
	}
	now = now.Add(10*time.Second - time.Second)
	if res, _ := q.WorkOnce(ctx); res.Processed {
		t.Errorf("退避未到期不应被领取: %+v", res)
	}
	now = now.Add(time.Second) // +10s

	// 第 2 次失败：安排 20s 后重试
	res, err = q.WorkOnce(ctx)
	if err != nil || !res.Processed || res.Err == nil || res.Failed {
		t.Fatalf("第 2 次失败结果异常: %+v, %v", res, err)
	}
	now = now.Add(20 * time.Second)

	// 第 3 次失败：达到最大次数，标记 failed_at
	res, err = q.WorkOnce(ctx)
	if err != nil || !res.Processed || res.Err == nil || !res.Failed {
		t.Fatalf("第 3 次失败应标记为最终失败: %+v, %v", res, err)
	}
	if attempts != 3 {
		t.Errorf("处理器应执行 3 次，实际 %d", attempts)
	}
	// 失败后不再被领取
	if res, _ := q.WorkOnce(ctx); res.Processed {
		t.Errorf("失败任务不应再被领取: %+v", res)
	}
	stats, err := q.Stats(ctx)
	if err != nil || stats.Failed != 1 || stats.Pending != 0 || stats.Total != 1 {
		t.Errorf("统计异常: %+v, %v", stats, err)
	}
	recent, err := q.Recent(ctx, 5)
	if err != nil || len(recent) != 1 {
		t.Fatalf("Recent: %+v, %v", recent, err)
	}
	if recent[0].ID != id || recent[0].Attempts != 3 || recent[0].FailedAt == nil || recent[0].LastError == "" {
		t.Errorf("失败任务记录异常: %+v", recent[0])
	}

	// 清理：未到期不清理，到期后清理
	if n, err := q.PruneFailed(ctx, 7*24*time.Hour); err != nil || n != 0 {
		t.Errorf("未到期的失败任务不应被清理: n=%d err=%v", n, err)
	}
	now = now.Add(8 * 24 * time.Hour)
	if n, err := q.PruneFailed(ctx, 7*24*time.Hour); err != nil || n != 1 {
		t.Errorf("到期失败任务应被清理: n=%d err=%v", n, err)
	}
}

func TestQueuePanicRecoveredAndDelayed(t *testing.T) {
	ctx := context.Background()
	db := newQueueTestDB(t)
	now := time.Unix(1_800_000_000, 0)
	q := NewQueue(db, nil, QueueConfig{Name: "default", MaxAttempts: 1, RetryDelay: time.Second})
	q.SetClock(func() time.Time { return now })

	q.Register("demo.panic", func(context.Context, json.RawMessage) error {
		panic("handler exploded")
	})
	future := now.Add(time.Hour)
	if _, err := q.DispatchAt(ctx, "custom", "demo.panic", map[string]int{"x": 1}, future); err != nil {
		t.Fatalf("DispatchAt: %v", err)
	}
	// 还未到执行时间
	if res, _ := q.WorkOnceIn(ctx, "custom"); res.Processed {
		t.Errorf("未到期的延迟任务不应被领取: %+v", res)
	}
	now = future.Add(time.Second)
	res, err := q.WorkOnceIn(ctx, "custom")
	if err != nil || !res.Processed || res.Err == nil || !res.Failed {
		t.Fatalf("panic 应被捕获并记为失败: %+v, %v", res, err)
	}
	if !strings.Contains(res.Err.Error(), "panic") {
		t.Errorf("错误信息应包含 panic: %v", res.Err)
	}
}
