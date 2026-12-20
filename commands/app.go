package commands

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"math/big"
	"path/filepath"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/bootstrap"
	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/database/migrations"
)

// appEnv 是一次 CLI 命令构建出的应用环境（用于获取 *sql.DB 与各服务）。
type appEnv struct {
	app *webman.App
	db  *sql.DB
}

// openApp 在指定根目录构建完整应用（执行 bootstrap.Setup，但不自动迁移）。
func openApp(base string) (*appEnv, error) {
	if strings.TrimSpace(base) == "" {
		base = "."
	}
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	app, _, err := webman.BuildApp(bootstrap.OptionsAt(base))
	if err != nil {
		return nil, err
	}
	db, err := webman.Resolve[*sql.DB]()
	if err != nil {
		_ = app.Logger().Close()
		return nil, fmt.Errorf("解析数据库连接失败: %w", err)
	}
	return &appEnv{app: app, db: db}, nil
}

func (e *appEnv) close() {
	if e == nil {
		return
	}
	if e.db != nil {
		_ = e.db.Close()
	}
	if e.app != nil && e.app.Logger() != nil {
		_ = e.app.Logger().Close()
	}
}

// migrateAll 执行全部未应用的迁移。
func migrateAll(ctx context.Context, db *sql.DB) ([]database.Migration, error) {
	return database.Migrate(ctx, db, migrations.All())
}

// generatePassword 生成 16 位随机密码（大小写字母与数字，排除易混淆字符）。
func generatePassword() (string, error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	const length = 16
	var b strings.Builder
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", fmt.Errorf("生成随机密码失败: %w", err)
		}
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String(), nil
}

// formatTime 把时间格式化为本地时间文本；零值显示为 "—"。
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}
