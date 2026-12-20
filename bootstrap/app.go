// Package bootstrap 负责 wmcms 的应用装配：定位应用根目录、加载 .env、
// 打开数据库、构建服务并注册到 webmango 容器，同时把路由注册函数交给框架。
package bootstrap

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/handlers/admin"
	"github.com/momochong0/wmcms/handlers/api"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/handlers/site"
	"github.com/momochong0/wmcms/jobs"
	"github.com/momochong0/wmcms/listeners"
	"github.com/momochong0/wmcms/resources"
	"github.com/momochong0/wmcms/routes"
	"github.com/momochong0/wmcms/schedule"
	"github.com/momochong0/wmcms/services"
)

// 应用名称与版本号（同时用于 CLI version 与 /api/v1/health）。
const (
	AppName = "wmcms"
	Version = "1.0.0"
)

// BasePath 定位应用根目录（包含 config/app.yaml 的目录）：
// 优先取环境变量 WMCMS_BASE_PATH，其次当前工作目录，最后可执行文件所在目录。
func BasePath() string {
	if v := strings.TrimSpace(os.Getenv("WMCMS_BASE_PATH")); v != "" {
		if abs, err := filepath.Abs(v); err == nil {
			return abs
		}
		return v
	}
	var candidates []string
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, cwd)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe))
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "config", "app.yaml")); err == nil {
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return "."
}

// Options 返回生产入口使用的 webman 选项：先加载 .env（不覆盖已有环境变量），再按 BasePath 装配。
func Options() webman.Options {
	base := BasePath()
	if err := LoadEnv(filepath.Join(base, ".env")); err != nil {
		fmt.Fprintf(os.Stderr, "wmcms: 加载 .env 失败: %v\n", err)
	}
	return OptionsAt(base)
}

// OptionsAt 返回指定根目录的 webman 选项，不读取 .env。
// 测试通过它配合 t.Setenv 隔离数据库、运行时与上传目录。
func OptionsAt(basePath string) webman.Options {
	if abs, err := filepath.Abs(basePath); err == nil {
		basePath = abs
	}
	return webman.Options{
		Name:     AppName,
		Version:  Version,
		BasePath: basePath,
		Setup:    Setup,
		Routes:   routes.Register,
	}
}

// Setup 由 webmango 在构建应用时调用（HTTP worker 与自定义进程各执行一次）。
// 它只负责装配依赖，不会自动执行数据库迁移；首次使用请先运行 `wmcms install` 或 `wmcms migrate`。
func Setup(rt *webman.Runtime) error {
	app := rt.App
	base := app.RootDir()
	cfg := app.Config()
	logger := app.Logger()

	// 1. 确保默认模板与静态资源已释放到 resources/（已存在的文件不覆盖）。
	if err := resources.Ensure(base); err != nil {
		return fmt.Errorf("释放默认资源失败: %w", err)
	}

	// 2. 打开 SQLite 数据库。
	dbPath := database.ResolvePath(base, cfg.String("database.path", "storage/database.sqlite"))
	db, err := database.Open(dbPath)
	if err != nil {
		return err
	}

	// 3. 业务服务。
	ev := app.Events()
	authSvc := services.NewAuth(db)
	articles := services.NewArticles(db, ev, logger)
	categories := services.NewCategories(db)
	tags := services.NewTags(db)
	pages := services.NewPages(db)
	settings := services.NewSettings(db)

	uploadsDir := database.ResolvePath(base, cfg.String("database.uploads_path", "storage/uploads"))
	media := services.NewMedia(db, uploadsDir, cfg.Int("database.media_max_mb", 5))

	queue := services.NewQueue(db, logger, services.QueueConfig{
		Name:        cfg.String("queue.name", "default"),
		MaxAttempts: cfg.Int("queue.max_attempts", 3),
		RetryDelay:  time.Duration(cfg.Int("queue.retry_delay_seconds", 10)) * time.Second,
	})

	// 4. 队列任务处理器、事件监听器与定时任务内核。
	jobs.RegisterAll(queue, articles)
	listeners.Register(ev, logger)
	pruneDays := cfg.Int("queue.prune_after_days", 7)
	if pruneDays < 1 {
		pruneDays = 7
	}
	kernel := schedule.New(articles, queue, time.Duration(pruneDays)*24*time.Hour)

	// 5. 注册到 webmango 容器，供路由、处理器、CLI 命令与自定义进程解析。
	webman.Set(db)
	webman.Set(authSvc)
	webman.Set(articles)
	webman.Set(categories)
	webman.Set(tags)
	webman.Set(pages)
	webman.Set(settings)
	webman.Set(media)
	webman.Set(queue)
	webman.Set(kernel)

	// 6. 视图渲染器与处理器。
	viewDir := cfg.String("view.dir", "resources/views")
	renderer := render.New(base, viewDir, !cfg.Bool("app.debug", false), settings, pages)
	webman.Set(renderer)

	webman.Set(site.New(renderer, articles, categories, tags, pages, settings, media, logger))
	webman.Set(api.New(db, articles, categories, tags, pages, settings, Version))
	webman.Set(admin.New(renderer, authSvc, articles, categories, tags, pages, settings, media, queue, ev, logger, Version))
	return nil
}
