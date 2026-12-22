package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/momochong0/webmango/go/webman"
)

// JobHandler 是队列任务处理器：payload 为派发时序列化的 JSON。
type JobHandler func(ctx context.Context, payload json.RawMessage) error

// QueueConfig 是队列服务配置。
type QueueConfig struct {
	Name        string
	MaxAttempts int
	RetryDelay  time.Duration
	MaxBackoff  time.Duration
}

// Queue 是基于数据库的轻量级任务队列：支持延迟派发、指数退避重试、
// 失败任务列表/重试/删除/清空与到期清理。
// 任务记录保存在 SQLite 的 jobs 表，多个进程通过原子 UPDATE ... RETURNING 领取任务。
type Queue struct {
	db       *sql.DB
	logger   *webman.Logger
	cfg      QueueConfig
	mu       sync.RWMutex
	handlers map[string]JobHandler
	clock    func() time.Time
}

// NewQueue 创建队列服务。
func NewQueue(db *sql.DB, logger *webman.Logger, cfg QueueConfig) *Queue {
	if cfg.Name == "" {
		cfg.Name = "default"
	}
	if cfg.MaxAttempts < 1 {
		cfg.MaxAttempts = 3
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = 10 * time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = time.Hour
	}
	return &Queue{
		db:       db,
		logger:   logger,
		cfg:      cfg,
		handlers: map[string]JobHandler{},
		clock:    time.Now,
	}
}

// QueueName 返回默认队列名称。
func (q *Queue) QueueName() string { return q.cfg.Name }

// SetClock 替换时钟函数（主要用于测试退避/清理逻辑）；传入 nil 恢复系统时钟。
func (q *Queue) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	q.clock = fn
}

func (q *Queue) now() time.Time { return q.clock() }

// Register 注册任务处理器（同名处理器会被覆盖）。
func (q *Queue) Register(name string, h JobHandler) {
	if strings.TrimSpace(name) == "" || h == nil {
		panic("queue: 任务名称与处理器不能为空")
	}
	q.mu.Lock()
	q.handlers[name] = h
	q.mu.Unlock()
}

// Job 是队列中的一条任务记录。
type Job struct {
	ID          int64
	Queue       string
	Name        string
	Payload     string
	Attempts    int
	MaxAttempts int
	AvailableAt time.Time
	ReservedAt  *time.Time
	FailedAt    *time.Time
	LastError   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// QueueStats 是队列统计信息。
type QueueStats struct {
	Pending  int
	Reserved int
	Failed   int
	Total    int
}

// WorkResult 描述一次任务处理的结果。
type WorkResult struct {
	Processed bool
	JobID     int64
	Job       string
	Err       error // 处理器返回的错误（已按策略记录重试或失败）
	Failed    bool  // 是否已达到最大尝试次数并标记为失败
}

// Dispatch 把任务派发到默认队列，立即可执行。
func (q *Queue) Dispatch(ctx context.Context, name string, payload any) (int64, error) {
	return q.DispatchAt(ctx, q.cfg.Name, name, payload, q.now())
}

// DispatchAt 把任务派发到指定队列，并在 availableAt 之后才可被领取。
func (q *Queue) DispatchAt(ctx context.Context, queue, name string, payload any, availableAt time.Time) (int64, error) {
	return q.enqueue(ctx, q.db, queue, name, payload, availableAt)
}

// DispatchTx 将任务与业务记录放入同一事务，提交后才可领取。
func (q *Queue) DispatchTx(ctx context.Context, tx *sql.Tx, name string, payload any) (int64, error) {
	return q.enqueue(ctx, tx, q.cfg.Name, name, payload, q.now())
}

func (q *Queue) enqueue(ctx context.Context, db dbtx, queue, name string, payload any, availableAt time.Time) (int64, error) {
	if strings.TrimSpace(name) == "" {
		return 0, errors.New("queue: 任务名称不能为空")
	}
	if queue == "" {
		queue = q.cfg.Name
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("queue: 任务负载序列化失败: %w", err)
	}
	if string(raw) == "null" {
		raw = []byte("{}")
	}
	now := q.now().Unix()
	res, err := db.ExecContext(ctx,
		`INSERT INTO jobs(queue, job, payload, attempts, max_attempts, available_at, created_at, updated_at)
		 VALUES(?,?,?,0,?,?,?,?)`,
		queue, name, string(raw), q.cfg.MaxAttempts, availableAt.Unix(), now, now)
	if err != nil {
		return 0, fmt.Errorf("queue: 派发任务失败: %w", err)
	}
	return res.LastInsertId()
}

const jobColumns = `id, queue, job, payload, attempts, max_attempts, available_at, reserved_at, failed_at, last_error, created_at, updated_at`

func scanJob(sc interface{ Scan(dest ...any) error }) (*Job, error) {
	var j Job
	var avail, created, updated int64
	var reserved, failed sql.NullInt64
	if err := sc.Scan(&j.ID, &j.Queue, &j.Name, &j.Payload, &j.Attempts, &j.MaxAttempts,
		&avail, &reserved, &failed, &j.LastError, &created, &updated); err != nil {
		return nil, err
	}
	j.AvailableAt = timeFromUnix(avail)
	j.ReservedAt = timePtrFromNull(reserved)
	j.FailedAt = timePtrFromNull(failed)
	j.CreatedAt = timeFromUnix(created)
	j.UpdatedAt = timeFromUnix(updated)
	return &j, nil
}

// WorkOnce 从默认队列领取并处理一条到期任务。没有可处理任务时返回 Processed=false。
func (q *Queue) WorkOnce(ctx context.Context) (WorkResult, error) {
	return q.WorkOnceIn(ctx, q.cfg.Name)
}

// WorkOnceIn 从指定队列领取并处理一条到期任务。
// 返回值 err 仅表示数据库/基础设施错误；处理器错误记录在 WorkResult.Err 中。
func (q *Queue) WorkOnceIn(ctx context.Context, queue string) (WorkResult, error) {
	if queue == "" {
		queue = q.cfg.Name
	}
	nowUnix := q.now().Unix()
	// 单条原子语句完成“挑选 + 占位 + attempts+1”，避免多进程重复领取。
	row := q.db.QueryRowContext(ctx,
		`UPDATE jobs SET reserved_at = ?, attempts = attempts + 1, updated_at = ?
		 WHERE id = (
			SELECT id FROM jobs
			WHERE queue = ? AND reserved_at IS NULL AND failed_at IS NULL AND available_at <= ?
			ORDER BY available_at ASC, id ASC LIMIT 1
		 )
		 RETURNING `+jobColumns,
		nowUnix, nowUnix, queue, nowUnix)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkResult{}, nil
	}
	if err != nil {
		return WorkResult{}, fmt.Errorf("queue: 领取任务失败: %w", err)
	}
	res := WorkResult{Processed: true, JobID: job.ID, Job: job.Name}

	q.mu.RLock()
	handler, ok := q.handlers[job.Name]
	q.mu.RUnlock()

	var handlerErr error
	if !ok {
		handlerErr = fmt.Errorf("未注册的任务处理器: %s", job.Name)
	} else {
		handlerErr = invokeJobHandler(ctx, handler, json.RawMessage(job.Payload))
	}

	// 使用独立的超时上下文记录结果，避免原 ctx 被取消导致任务状态无法写回。
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	finishUnix := q.now().Unix()

	if handlerErr == nil {
		if _, err := q.db.ExecContext(saveCtx, `DELETE FROM jobs WHERE id = ?`, job.ID); err != nil {
			return res, fmt.Errorf("queue: 删除已完成任务失败: %w", err)
		}
		return res, nil
	}

	res.Err = handlerErr
	lastErr := truncateRunes(handlerErr.Error(), 1000)
	if job.Attempts >= job.MaxAttempts {
		res.Failed = true
		if _, err := q.db.ExecContext(saveCtx,
			`UPDATE jobs SET failed_at = ?, reserved_at = NULL, last_error = ?, updated_at = ? WHERE id = ?`,
			finishUnix, lastErr, finishUnix, job.ID); err != nil {
			return res, fmt.Errorf("queue: 记录失败任务失败: %w", err)
		}
		if q.logger != nil {
			q.logger.Errorf("队列任务 %s (id=%d) 重试 %d 次后失败: %v", job.Name, job.ID, job.Attempts, handlerErr)
		}
		return res, nil
	}

	delay := q.backoff(job.Attempts)
	nextAt := q.now().Add(delay).Unix()
	if _, err := q.db.ExecContext(saveCtx,
		`UPDATE jobs SET reserved_at = NULL, available_at = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		nextAt, lastErr, finishUnix, job.ID); err != nil {
		return res, fmt.Errorf("queue: 释放任务失败: %w", err)
	}
	if q.logger != nil {
		q.logger.Warnf("队列任务 %s (id=%d) 第 %d 次执行失败，%s 后重试: %v", job.Name, job.ID, job.Attempts, delay, handlerErr)
	}
	return res, nil
}

// backoff 计算第 attempts 次失败后的重试等待时间：基数按 2 的幂指数增长，并以 MaxBackoff 封顶。
func (q *Queue) backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	delay := q.cfg.RetryDelay
	max := q.cfg.MaxBackoff
	if max > 0 && delay > max {
		return max
	}
	for i := 1; i < attempts; i++ {
		if delay > (1<<62)/2 {
			break
		}
		delay *= 2
		if max > 0 && delay >= max {
			return max
		}
	}
	if max > 0 && delay > max {
		return max
	}
	return delay
}

func invokeJobHandler(ctx context.Context, h JobHandler, payload json.RawMessage) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("任务处理器 panic: %v", r)
		}
	}()
	return h(ctx, payload)
}

// Stats 返回队列统计信息。
func (q *Queue) Stats(ctx context.Context) (QueueStats, error) {
	var pending, reserved, failed, total int64
	err := q.db.QueryRowContext(ctx,
		`SELECT
			COALESCE(SUM(CASE WHEN failed_at IS NULL AND reserved_at IS NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN failed_at IS NULL AND reserved_at IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN failed_at IS NOT NULL THEN 1 ELSE 0 END), 0),
			COUNT(*)
		 FROM jobs`).Scan(&pending, &reserved, &failed, &total)
	if err != nil {
		return QueueStats{}, err
	}
	return QueueStats{Pending: int(pending), Reserved: int(reserved), Failed: int(failed), Total: int(total)}, nil
}

// Recent 返回最近创建的若干任务（后台仪表盘展示用）。
func (q *Queue) Recent(ctx context.Context, limit int) ([]Job, error) {
	if limit < 1 {
		limit = 5
	}
	if limit > 50 {
		limit = 50
	}
	rows, err := q.db.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM jobs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Job, 0, limit)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// JobPage 是失败任务的分页结果。
type JobPage struct {
	Items   []Job
	Total   int
	Page    int
	PerPage int
}

// Failed 分页查询已标记失败的任务（最新的在前）。
func (q *Queue) Failed(ctx context.Context, page, perPage int) (*JobPage, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 15
	}
	if perPage > 100 {
		perPage = 100
	}
	var total int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE failed_at IS NOT NULL`).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := q.db.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM jobs WHERE failed_at IS NOT NULL ORDER BY failed_at DESC, id DESC LIMIT ? OFFSET ?`,
		perPage, (page-1)*perPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Job, 0, perPage)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &JobPage{Items: items, Total: total, Page: page, PerPage: perPage}, nil
}

// RetryFailed 把指定失败任务重新放回队列（清零尝试次数与错误信息）；任务不存在或未失败返回 ErrNotFound。
func (q *Queue) RetryFailed(ctx context.Context, id int64) error {
	now := q.now().Unix()
	res, err := q.db.ExecContext(ctx,
		`UPDATE jobs SET failed_at = NULL, reserved_at = NULL, attempts = 0, available_at = ?, last_error = '', updated_at = ?
		 WHERE id = ? AND failed_at IS NOT NULL`, now, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RetryAllFailed 把全部失败任务重新放回队列，返回重试条数。
func (q *Queue) RetryAllFailed(ctx context.Context) (int64, error) {
	now := q.now().Unix()
	res, err := q.db.ExecContext(ctx,
		`UPDATE jobs SET failed_at = NULL, reserved_at = NULL, attempts = 0, available_at = ?, last_error = '', updated_at = ?
		 WHERE failed_at IS NOT NULL`, now, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteFailed 删除指定失败任务记录；不存在或未失败返回 ErrNotFound。
func (q *Queue) DeleteFailed(ctx context.Context, id int64) error {
	res, err := q.db.ExecContext(ctx, `DELETE FROM jobs WHERE id = ? AND failed_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FlushFailed 清空全部失败任务记录，返回删除条数。
func (q *Queue) FlushFailed(ctx context.Context) (int64, error) {
	res, err := q.db.ExecContext(ctx, `DELETE FROM jobs WHERE failed_at IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PruneFailed 清理失败时间早于 maxAge 之前的失败任务记录，返回删除条数。
func (q *Queue) PruneFailed(ctx context.Context, maxAge time.Duration) (int64, error) {
	if maxAge < 0 {
		maxAge = 0
	}
	cutoff := q.now().Add(-maxAge).Unix()
	res, err := q.db.ExecContext(ctx, `DELETE FROM jobs WHERE failed_at IS NOT NULL AND failed_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
