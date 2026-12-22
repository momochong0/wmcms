package services

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/validation"
)

// 密码哈希参数：PBKDF2-HMAC-SHA256。
const (
	pbkdf2Iterations = 120000
	pbkdf2KeyLen     = 32
	pbkdf2SaltLen    = 16
	pbkdf2Prefix     = "pbkdf2-sha256"
)

// HashPassword 使用随机盐的 PBKDF2-HMAC-SHA256 生成密码哈希。
// 输出格式：pbkdf2-sha256$<iterations>$<salt>$<key>。
func HashPassword(password string) (string, error) {
	salt := make([]byte, pbkdf2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("生成随机盐失败: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", fmt.Errorf("计算密码哈希失败: %w", err)
	}
	return fmt.Sprintf("%s$%d$%s$%s", pbkdf2Prefix, pbkdf2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword 以恒定时间比较密码与存储的哈希。
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != pbkdf2Prefix {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1000 || iter > 10_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 || len(want) > 128 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyPasswordHash 用于用户不存在时仍执行一次哈希校验，降低计时旁路风险。
var dummyPasswordHash = func() string {
	h, _ := HashPassword("wmcms-dummy-password")
	return h
}()

// Auth 提供用户认证、账号管理与密码修改。
type Auth struct {
	db *sql.DB
}

// NewAuth 创建认证服务。
func NewAuth(db *sql.DB) *Auth { return &Auth{db: db} }

const userColumns = `id, name, email, role, active, last_login_at, created_at, updated_at`

func scanUser(sc interface{ Scan(dest ...any) error }) (*models.User, error) {
	var u models.User
	var active int
	var lastLogin sql.NullInt64
	var created, updated int64
	if err := sc.Scan(&u.ID, &u.Name, &u.Email, &u.Role, &active, &lastLogin, &created, &updated); err != nil {
		return nil, err
	}
	u.Active = active == 1
	u.LastLoginAt = timePtrFromNull(lastLogin)
	u.CreatedAt = timeFromUnix(created)
	u.UpdatedAt = timeFromUnix(updated)
	return &u, nil
}

// passwordRule 是用户密码统一规则（校验器内置 min/max 按字符数计算）。
const passwordRule = "required|string|min:8|max:128"

// passwordMessages 保持服务层既有的中文密码提示。
func passwordMessages(field string) map[string]string {
	return map[string]string{
		field + ".required": "密码至少需要 8 位",
		field + ".string":   "密码至少需要 8 位",
		field + ".min":      "密码至少需要 8 位",
		field + ".max":      "密码长度不能超过 128 位",
	}
}

func validatePassword(password string) string {
	v := validation.Make(
		map[string]any{"password": password},
		validation.Rules{"password": passwordRule},
		validation.Messages(passwordMessages("password")),
	)
	return v.First("password")
}

// Login 校验邮箱与密码；成功后更新最后登录时间。
// 无论账号不存在、密码错误还是账号停用，密码错误时统一返回 ErrInvalidCredentials。
func (s *Auth) Login(ctx context.Context, email, password string) (*models.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil, ErrInvalidCredentials
	}
	var hash string
	var active int
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id, password_hash, active FROM users WHERE email = ?`, email).Scan(&id, &hash, &active)
	if errors.Is(err, sql.ErrNoRows) {
		VerifyPassword(password, dummyPasswordHash)
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if !VerifyPassword(password, hash) {
		return nil, ErrInvalidCredentials
	}
	if active != 1 {
		return nil, ErrUserDisabled
	}
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`, now, now, id); err != nil {
		return nil, err
	}
	return s.UserByID(ctx, id)
}

// CreateUser 创建用户并返回实体。密码以 PBKDF2 哈希存储。
func (s *Auth) CreateUser(ctx context.Context, name, email, password, role string) (*models.User, error) {
	name = strings.TrimSpace(name)
	email = strings.ToLower(strings.TrimSpace(email))
	role = strings.TrimSpace(role)
	if role == "" {
		role = models.RoleEditor
	}
	messages := passwordMessages("password")
	for k, v := range map[string]string{
		"name.required":  "姓名不能为空",
		"name.string":    "姓名不能为空",
		"name.max":       "姓名不能超过 60 个字符",
		"email.required": "邮箱不能为空",
		"email.email":    "邮箱格式不正确",
		"email.max":      "邮箱格式不正确",
		"role.in":        "角色只能是 admin 或 editor 或 sales",
	} {
		messages[k] = v
	}
	v := validation.Make(
		map[string]any{"name": name, "email": email, "password": password, "role": role},
		validation.Rules{
			"name":     "required|string|max:60",
			"email":    "required|email|max:120",
			"password": passwordRule,
			"role":     "in:" + strings.Join(models.UserRoles, ","),
		},
		validation.Labels(map[string]string{"name": "姓名", "email": "邮箱", "password": "密码", "role": "角色"}),
		validation.Messages(messages),
	)
	if v.Fails() {
		return nil, v.Errors()
	}
	errs := ValidationErrors{}
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM users WHERE email = ?`, email).Scan(&one)
	if err == nil {
		errs.Add("email", "该邮箱已被使用")
		return nil, errs
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users(name, email, password_hash, role, active, created_at, updated_at) VALUES(?,?,?,?,1,?,?)`,
		name, email, hash, role, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.UserByID(ctx, id)
}

// UserByID 按 ID 查询用户。
func (s *Auth) UserByID(ctx context.Context, id int64) (*models.User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// FindByEmail 按邮箱查询用户。
func (s *Auth) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE email = ?`, email))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// ListUsers 返回全部用户（按 ID 升序）。
func (s *Auth) ListUsers(ctx context.Context) ([]models.User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// CountUsers 返回用户总数。
func (s *Auth) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// SetPassword 重置指定用户的密码。
func (s *Auth) SetPassword(ctx context.Context, userID int64, newPassword string) error {
	if msg := validatePassword(newPassword); msg != "" {
		return ValidationErrors{"password": msg}
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, time.Now().Unix(), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPasswordByEmail 按邮箱重置密码。
func (s *Auth) SetPasswordByEmail(ctx context.Context, email, newPassword string) error {
	u, err := s.FindByEmail(ctx, email)
	if err != nil {
		return err
	}
	return s.SetPassword(ctx, u.ID, newPassword)
}

// ChangePassword 校验当前密码后修改用户密码。
func (s *Auth) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	messages := passwordMessages("password")
	messages["current_password.required"] = "请输入当前密码"
	v := validation.Make(
		map[string]any{"current_password": currentPassword, "password": newPassword},
		validation.Rules{
			"current_password": "required",
			"password":         passwordRule,
		},
		validation.Labels(map[string]string{"current_password": "当前密码", "password": "密码"}),
		validation.Messages(messages),
	)
	if v.Fails() {
		return v.Errors()
	}
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !VerifyPassword(currentPassword, hash) {
		return ValidationErrors{"current_password": "当前密码不正确"}
	}
	return s.SetPassword(ctx, userID, newPassword)
}
