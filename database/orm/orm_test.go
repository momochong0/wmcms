package orm_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/orm"
)

type testUser struct {
	ID        int64      `db:"id"`
	Name      string     `db:"name"`
	Email     string     `db:"email"`
	Active    bool       `db:"active"`
	Note      *string    `db:"note"`
	Age       *int64     `db:"age"`
	CreatedAt time.Time  `db:"created_at"`
	UpdatedAt time.Time  `db:"updated_at"`
	DeletedAt *time.Time `db:"deleted_at"`
}

func (testUser) TableName() string { return "orm_users" }

type AuditLog struct {
	ID   int64  `db:"id"`
	Text string `db:"text"`
}

func openTestDB(t *testing.T) *orm.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "orm.sqlite"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	stmts := []string{
		`CREATE TABLE orm_users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			email TEXT NOT NULL UNIQUE,
			active INTEGER NOT NULL DEFAULT 1,
			note TEXT,
			age INTEGER,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			deleted_at INTEGER
		)`,
		`CREATE TABLE audit_logs (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("建表失败: %v", err)
		}
	}
	return orm.New(db)
}

func TestRepositoryCRUD(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := orm.NewRepository[testUser](db)
	if repo.Table() != "orm_users" || repo.PrimaryKey() != "id" {
		t.Fatalf("元数据异常: table=%q pk=%q", repo.Table(), repo.PrimaryKey())
	}

	note := "hello"
	u := &testUser{Name: "Alice", Email: "alice@example.com", Active: true, Note: &note}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if u.ID <= 0 {
		t.Fatalf("Create 应回填自增主键: %+v", u)
	}
	if u.CreatedAt.IsZero() || u.UpdatedAt.IsZero() {
		t.Fatalf("Create 应填充时间戳: %+v", u)
	}

	got, err := repo.Find(ctx, u.ID)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.Name != "Alice" || got.Email != "alice@example.com" || !got.Active || got.Note == nil || *got.Note != "hello" {
		t.Fatalf("Find 结果不符: %+v", got)
	}
	if got.Age != nil {
		t.Fatalf("NULL 指针字段应为 nil: %+v", got.Age)
	}

	// 验证 bool 以整数存储，且 nullable int 正常存取。
	age := int64(30)
	got.Age = &age
	got.Name = "Alice2"
	got.Active = false
	got.Note = nil
	oldUpdated := got.UpdatedAt
	time.Sleep(5 * time.Millisecond)
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !got.UpdatedAt.After(oldUpdated) {
		t.Fatalf("Update 应刷新 updated_at: old=%v new=%v", oldUpdated, got.UpdatedAt)
	}
	again, err := repo.Find(ctx, u.ID)
	if err != nil {
		t.Fatalf("Find after update: %v", err)
	}
	if again.Name != "Alice2" || again.Active || again.Note != nil || again.Age == nil || *again.Age != 30 {
		t.Fatalf("Update 后数据不符: %+v", again)
	}
	var active int
	if err := db.QueryRow(ctx, `SELECT active FROM orm_users WHERE id = ?`, u.ID).Scan(&active); err != nil || active != 0 {
		t.Fatalf("bool 应存为 0/1: active=%d err=%v", active, err)
	}

	// Save：有新主键走 Create。
	other := &testUser{Name: "Bob", Email: "bob@example.com", Active: true}
	if err := repo.Save(ctx, other); err != nil {
		t.Fatalf("Save create: %v", err)
	}
	if other.ID <= 0 {
		t.Fatalf("Save 应回填主键")
	}
	other.Name = "Bob2"
	if err := repo.Save(ctx, other); err != nil {
		t.Fatalf("Save update: %v", err)
	}
	if b, _ := repo.Find(ctx, other.ID); b.Name != "Bob2" {
		t.Fatalf("Save 未更新: %+v", b)
	}

	// 重复邮箱触发唯一约束错误。
	dup := &testUser{Name: "Dup", Email: "alice@example.com"}
	if err := repo.Create(ctx, dup); err == nil {
		t.Fatalf("重复邮箱应报错")
	}

	// 更新/删除不存在的记录返回 ErrNotFound。
	ghost := &testUser{ID: 99999, Name: "Ghost", Email: "ghost@example.com"}
	if err := repo.Update(ctx, ghost); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("更新不存在记录应返回 ErrNotFound: %v", err)
	}
	if err := repo.Delete(ctx, ghost); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("删除不存在记录应返回 ErrNotFound: %v", err)
	}
}

func TestQueryBuilder(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := orm.NewRepository[testUser](db)
	for i, name := range []string{"Carol", "Dave", "Eve", "Frank"} {
		u := &testUser{Name: name, Email: name + "@example.com", Active: i%2 == 0}
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
	}

	q := orm.NewQuery[testUser](db)
	all, err := q.OrderBy("id ASC").Get(ctx)
	if err != nil || len(all) != 4 {
		t.Fatalf("Get all: len=%d err=%v", len(all), err)
	}

	active, err := orm.NewQuery[testUser](db).WhereEq("active", true).OrderBy("id ASC").Get(ctx)
	if err != nil || len(active) != 2 || active[0].Name != "Carol" || active[1].Name != "Eve" {
		t.Fatalf("WhereEq bool 结果不符: %+v err=%v", active, err)
	}

	// 字段名可作为列名别名。
	byField, err := orm.NewQuery[testUser](db).WhereEq("Name", "Dave").First(ctx)
	if err != nil || byField.Email != "Dave@example.com" {
		t.Fatalf("WhereEq 字段名: %+v err=%v", byField, err)
	}

	in, err := orm.NewQuery[testUser](db).WhereIn("name", []any{"Carol", "Frank"}).OrderBy("id").Get(ctx)
	if err != nil || len(in) != 2 {
		t.Fatalf("WhereIn: len=%d err=%v", len(in), err)
	}
	empty, err := orm.NewQuery[testUser](db).WhereIn("name", nil).Get(ctx)
	if err != nil || len(empty) != 0 {
		t.Fatalf("空 WhereIn 应恒假: len=%d err=%v", len(empty), err)
	}
	nullNote, err := orm.NewQuery[testUser](db).WhereNull("note").Count(ctx)
	if err != nil || nullNote != 4 {
		t.Fatalf("WhereNull: n=%d err=%v", nullNote, err)
	}

	page, err := orm.NewQuery[testUser](db).OrderBy("id ASC").Paginate(ctx, 2, 2)
	if err != nil || page.Total != 4 || page.LastPage != 2 || page.Page != 2 || len(page.Items) != 2 || page.Items[0].Name != "Eve" {
		t.Fatalf("Paginate: %+v err=%v", page, err)
	}
	page, err = orm.NewQuery[testUser](db).OrderBy("id ASC").Paginate(ctx, 99, 2)
	if err != nil || page.Page != 2 {
		t.Fatalf("越界分页应钳制到末页: %+v err=%v", page, err)
	}

	// 子集查询 + Pluck + Count/Exists。
	names, err := orm.NewQuery[testUser](db).WhereEq("active", true).OrderBy("id ASC").Pluck(ctx, "name")
	if err != nil || len(names) != 2 || names[0] != "Carol" || names[1] != "Eve" {
		t.Fatalf("Pluck: %v err=%v", names, err)
	}
	subset, err := orm.NewQuery[testUser](db).Select("id", "name").WhereEq("name", "Carol").Get(ctx)
	if err != nil || len(subset) != 1 || subset[0].ID == 0 || subset[0].Name != "Carol" || subset[0].Email != "" {
		t.Fatalf("Select 子集: %+v err=%v", subset, err)
	}
	if ok, _ := orm.NewQuery[testUser](db).WhereEq("name", "Eve").Exists(ctx); !ok {
		t.Fatalf("Exists 应为 true")
	}
	if ok, _ := orm.NewQuery[testUser](db).WhereEq("name", "Nobody").Exists(ctx); ok {
		t.Fatalf("Exists 应为 false")
	}
	if _, err := orm.NewQuery[testUser](db).WhereEq("name", "Nobody").First(ctx); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("First 无记录应返回 ErrNotFound: %v", err)
	}

	// 批量更新/删除。
	n, err := orm.NewQuery[testUser](db).WhereEq("active", true).Update(ctx, map[string]any{"note": "batch"})
	if err != nil || n != 2 {
		t.Fatalf("批量 Update: n=%d err=%v", n, err)
	}
	noted, _ := orm.NewQuery[testUser](db).WhereEq("note", "batch").Count(ctx)
	if noted != 2 {
		t.Fatalf("批量更新影响行数不符: %d", noted)
	}
	if _, err := orm.NewQuery[testUser](db).Update(ctx, map[string]any{"note": "x"}); err == nil {
		t.Fatalf("无条件 Update 应被拒绝")
	}
	if _, err := orm.NewQuery[testUser](db).Delete(ctx); err == nil {
		t.Fatalf("无条件 Delete 应被拒绝")
	}
	if _, err := orm.NewQuery[testUser](db).WhereEq("name", "Nobody").Update(ctx, map[string]any{"bad_column": 1}); err == nil {
		t.Fatalf("未知列应报错")
	}

	// OrWhere：active=1 OR name=Dave。
	or, err := orm.NewQuery[testUser](db).WhereEq("active", true).OrWhere("name = ?", "Dave").OrderBy("id ASC").Get(ctx)
	if err != nil || len(or) != 3 {
		t.Fatalf("OrWhere: len=%d err=%v", len(or), err)
	}
}

func TestSoftDeleteAndRestore(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := orm.NewRepository[testUser](db)
	u := &testUser{Name: "GD", Email: "gd@example.com"}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.Delete(ctx, u); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.Find(ctx, u.ID); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("软删除后 Find 应返回 ErrNotFound: %v", err)
	}
	if ok, _ := repo.Exists(ctx, u.ID); ok {
		t.Fatalf("软删除后 Exists 应为 false")
	}
	deleted, err := repo.FindWithDeleted(ctx, u.ID)
	if err != nil || deleted.DeletedAt == nil {
		t.Fatalf("FindWithDeleted: %+v err=%v", deleted, err)
	}
	only, err := orm.NewQuery[testUser](db).OnlyDeleted().Get(ctx)
	if err != nil || len(only) != 1 || only[0].ID != u.ID {
		t.Fatalf("OnlyDeleted: %+v err=%v", only, err)
	}
	if err := repo.Delete(ctx, u); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("重复软删除应返回 ErrNotFound: %v", err)
	}
	if err := repo.Restore(ctx, u); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if _, err := repo.Find(ctx, u.ID); err != nil {
		t.Fatalf("Restore 后应可查询: %v", err)
	}
	if err := repo.ForceDelete(ctx, u); err != nil {
		t.Fatalf("ForceDelete: %v", err)
	}
	if _, err := repo.FindWithDeleted(ctx, u.ID); !errors.Is(err, orm.ErrNotFound) {
		t.Fatalf("ForceDelete 后应彻底删除: %v", err)
	}
}

func TestTransactionAndTableNaming(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	// 事务回滚。
	err := db.Transaction(ctx, func(ctx context.Context, tx *orm.DB) error {
		repo := orm.NewRepository[testUser](tx)
		if err := repo.Create(ctx, &testUser{Name: "Rollback", Email: "rb@example.com"}); err != nil {
			return err
		}
		return errors.New("rollback")
	})
	if err == nil {
		t.Fatalf("事务应返回回调错误")
	}
	if n, _ := orm.NewQuery[testUser](db).Count(ctx); n != 0 {
		t.Fatalf("回滚后不应有记录: %d", n)
	}

	// 事务提交。
	if err := db.Transaction(ctx, func(ctx context.Context, tx *orm.DB) error {
		_ = orm.NewQuery[testUser](tx)
		return nil
	}); err != nil {
		t.Fatalf("空事务提交失败: %v", err)
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *orm.DB) error {
		_, err := tx.Exec(ctx, `INSERT INTO orm_users(name, email, active, created_at, updated_at) VALUES('Tx','tx@example.com',1,1,1)`)
		return err
	}); err != nil {
		t.Fatalf("事务提交失败: %v", err)
	}
	if n, _ := orm.NewQuery[testUser](db).WhereEq("email", "tx@example.com").Count(ctx); n != 1 {
		t.Fatalf("提交后应存在记录")
	}

	// 默认表名：AuditLog -> audit_logs。
	logs := orm.NewRepository[AuditLog](db)
	if logs.Table() != "audit_logs" {
		t.Fatalf("默认表名 = %q, 期望 audit_logs", logs.Table())
	}
	if err := logs.Create(ctx, &AuditLog{Text: "hello"}); err != nil {
		t.Fatalf("Create AuditLog: %v", err)
	}
	if n, _ := orm.NewQuery[AuditLog](db).Count(ctx); n != 1 {
		t.Fatalf("audit_logs 记录数 = %d", n)
	}

	if err := db.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

type hookModel struct {
	ID        int64     `db:"id"`
	Name      string    `db:"name"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
	events    []string
}

func (hookModel) TableName() string { return "orm_hooks" }
func (m *hookModel) BeforeCreate(ctx context.Context) error {
	m.events = append(m.events, "before_create")
	return nil
}
func (m *hookModel) AfterCreate(ctx context.Context) error {
	m.events = append(m.events, "after_create")
	return nil
}
func (m *hookModel) BeforeUpdate(ctx context.Context) error {
	m.events = append(m.events, "before_update")
	return nil
}
func (m *hookModel) AfterUpdate(ctx context.Context) error {
	m.events = append(m.events, "after_update")
	return nil
}

func TestHooks(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if _, err := db.Exec(ctx, `CREATE TABLE orm_hooks (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, created_at INTEGER, updated_at INTEGER)`); err != nil {
		t.Fatalf("建表: %v", err)
	}
	repo := orm.NewRepository[hookModel](db)
	m := &hookModel{Name: "h"}
	if err := repo.Create(ctx, m); err != nil {
		t.Fatalf("Create: %v", err)
	}
	m.Name = "h2"
	if err := repo.Update(ctx, m); err != nil {
		t.Fatalf("Update: %v", err)
	}
	want := []string{"before_create", "after_create", "before_update", "after_update"}
	if len(m.events) != len(want) {
		t.Fatalf("钩子调用序列 = %v, 期望 %v", m.events, want)
	}
	for i := range want {
		if m.events[i] != want[i] {
			t.Fatalf("钩子调用序列 = %v, 期望 %v", m.events, want)
		}
	}
}

type stringPKModel struct {
	ID        string    `db:"id" orm:"pk"`
	Name      string    `db:"name"`
	CreatedAt time.Time `db:"created_at"`
}

func (stringPKModel) TableName() string { return "orm_string_pk" }

func TestRepositoryStringPrimaryKey(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if _, err := db.Exec(ctx, `CREATE TABLE orm_string_pk (id TEXT PRIMARY KEY, name TEXT NOT NULL, created_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("建表: %v", err)
	}
	repo := orm.NewRepository[stringPKModel](db)
	m := &stringPKModel{ID: "sess-001", Name: "会话"}
	if err := repo.Create(ctx, m); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if m.CreatedAt.IsZero() {
		t.Fatal("Create 应填充 created_at")
	}
	got, err := repo.Find(ctx, "sess-001")
	if err != nil || got.Name != "会话" {
		t.Fatalf("Find: %+v, %v", got, err)
	}
	got.Name = "已更新"
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update: %v", err)
	}
	again, err := repo.Find(ctx, "sess-001")
	if err != nil || again.Name != "已更新" {
		t.Fatalf("Update 后 Find: %+v, %v", again, err)
	}
	empty := &stringPKModel{}
	if err := repo.Update(ctx, empty); err == nil {
		t.Error("空字符串主键 Update 应返回错误")
	}
	if err := repo.Delete(ctx, again); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.Find(ctx, "sess-001"); !errors.Is(err, orm.ErrNotFound) {
		t.Errorf("删除后 Find 应返回 ErrNotFound: %v", err)
	}
}
