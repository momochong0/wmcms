package services

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
	"github.com/momochong0/wmcms/models"
)

func newTestDB(t *testing.T) *Auth {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "services.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(context.Background(), db, migrations.All()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewAuth(db)
}

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("s3cret-pass")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" || parts[1] != "120000" {
		t.Fatalf("哈希格式不符合预期: %q", hash)
	}
	if !VerifyPassword("s3cret-pass", hash) {
		t.Error("正确密码应校验通过")
	}
	if VerifyPassword("wrong-pass", hash) {
		t.Error("错误密码不应校验通过")
	}
	if VerifyPassword("s3cret-pass", "not-a-hash") {
		t.Error("畸形哈希不应校验通过")
	}
	hash2, err := HashPassword("s3cret-pass")
	if err != nil {
		t.Fatal(err)
	}
	if hash == hash2 {
		t.Error("两次哈希应使用不同的随机盐")
	}
}

func TestAuthUserLifecycle(t *testing.T) {
	ctx := context.Background()
	auth := newTestDB(t)

	// 校验错误
	if _, err := auth.CreateUser(ctx, "", "bad", "123", "root"); err == nil {
		t.Fatal("非法输入应返回校验错误")
	} else {
		var verrs ValidationErrors
		if !errors.As(err, &verrs) {
			t.Fatalf("应返回 ValidationErrors，得到 %T", err)
		}
		for _, key := range []string{"name", "email", "password", "role"} {
			if verrs[key] == "" {
				t.Errorf("缺少字段 %s 的错误信息: %v", key, verrs)
			}
		}
	}

	u, err := auth.CreateUser(ctx, "张三", "Zhang@Example.com", "password123", models.RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if u.Email != "zhang@example.com" || u.Role != models.RoleAdmin || !u.IsAdmin() || !u.Active {
		t.Errorf("创建的用户字段异常: %+v", u)
	}
	if n, err := auth.CountUsers(ctx); err != nil || n != 1 {
		t.Errorf("CountUsers = %d, %v", n, err)
	}
	// 重复邮箱
	if _, err := auth.CreateUser(ctx, "李四", "zhang@example.com", "password123", models.RoleEditor); err == nil {
		t.Error("重复邮箱应创建失败")
	}
	// 默认角色 editor
	e, err := auth.CreateUser(ctx, "李四", "li@example.com", "password456", "")
	if err != nil {
		t.Fatalf("CreateUser editor: %v", err)
	}
	if e.Role != models.RoleEditor || e.IsAdmin() {
		t.Errorf("默认角色应为 editor: %+v", e)
	}

	// 登录：邮箱大小写与空白不敏感
	logged, err := auth.Login(ctx, "  ZHANG@example.com ", "password123")
	if err != nil || logged.ID != u.ID {
		t.Fatalf("Login: %+v, %v", logged, err)
	}
	if logged.LastLoginAt == nil {
		t.Error("登录后应更新 LastLoginAt")
	}
	if _, err := auth.Login(ctx, "zhang@example.com", "bad-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("错误密码应返回 ErrInvalidCredentials，得到 %v", err)
	}
	if _, err := auth.Login(ctx, "nobody@example.com", "whatever1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("不存在账号应返回 ErrInvalidCredentials，得到 %v", err)
	}
	if _, err := auth.Login(ctx, "", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("空输入应返回 ErrInvalidCredentials，得到 %v", err)
	}

	// 停用账号
	db := auth.db
	if _, err := db.ExecContext(ctx, `UPDATE users SET active = 0 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Login(ctx, "zhang@example.com", "password123"); !errors.Is(err, ErrUserDisabled) {
		t.Errorf("停用账号应返回 ErrUserDisabled，得到 %v", err)
	}

	// 修改密码
	if err := auth.ChangePassword(ctx, e.ID, "wrong", "newpassword1"); err == nil {
		t.Error("当前密码错误应失败")
	} else {
		var verrs ValidationErrors
		if !errors.As(err, &verrs) || verrs["current_password"] == "" {
			t.Errorf("应返回 current_password 字段错误，得到 %v", err)
		}
	}
	if err := auth.ChangePassword(ctx, e.ID, "password456", "short"); err == nil {
		t.Error("新密码过短应失败")
	}
	if err := auth.ChangePassword(ctx, e.ID, "password456", "newpassword1"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if _, err := auth.Login(ctx, "li@example.com", "newpassword1"); err != nil {
		t.Errorf("新密码应可登录: %v", err)
	}

	// 按邮箱重置密码
	if err := auth.SetPasswordByEmail(ctx, "zhang@example.com", "resetpass99"); err != nil {
		t.Fatalf("SetPasswordByEmail: %v", err)
	}
	if err := auth.SetPasswordByEmail(ctx, "missing@example.com", "resetpass99"); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的用户应返回 ErrNotFound，得到 %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET active = 1 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Login(ctx, "zhang@example.com", "resetpass99"); err != nil {
		t.Errorf("重置后的密码应可登录: %v", err)
	}

	if users, err := auth.ListUsers(ctx); err != nil || len(users) != 2 {
		t.Errorf("ListUsers = %d, %v", len(users), err)
	}
	if got, err := auth.FindByEmail(ctx, "LI@example.com"); err != nil || got.ID != e.ID {
		t.Errorf("FindByEmail: %+v, %v", got, err)
	}
	if _, err := auth.UserByID(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的 ID 应返回 ErrNotFound，得到 %v", err)
	}
}
