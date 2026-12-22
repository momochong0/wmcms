package bootstrap

import (
	"database/sql"
	"fmt"
	"github.com/momochong0/wmcms/plugins"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/assets"
	"github.com/momochong0/wmcms/cache"
	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/handlers/admin"
	"github.com/momochong0/wmcms/handlers/api"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/handlers/site"
	"github.com/momochong0/wmcms/jobs"
	"github.com/momochong0/wmcms/listeners"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/realtime"
	"github.com/momochong0/wmcms/resources"
	"github.com/momochong0/wmcms/routes"
	"github.com/momochong0/wmcms/schedule"
	"github.com/momochong0/wmcms/services"
)

// 应用名称与版本号（同时用于 CLI version 与 /api/v1/health）。
const (
	AppName = "wmcms"
	Version = "1.1.0"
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

// sameSiteFromConfig 解析 same_site 配置（lax | strict | none）。
func sameSiteFromConfig(raw string) http.SameSite {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "strict":
		return http.SameSiteStrictMode
	case "none":
		return http.SameSiteNoneMode
	default:
		return http.SameSiteLaxMode
	}
}

// Setup 由 webmango 在构建应用时调用（HTTP worker 与自定义进程各执行一次）。
// 它只负责装配依赖，不会自动执行数据库迁移；首次使用请先运行 `wmcms install` 或 `wmcms migrate`。
func Setup(rt *webman.Runtime) error {
	app := rt.App
	base := app.RootDir()
	cfg := app.Config()
	extensions := plugins.New(cfg)
	webman.Set(extensions)
	logger := app.Logger()

	// 1. 确保默认模板与静态资源已释放到 resources/（已存在的文件不覆盖）。
	if err := resources.Ensure(base); err != nil {
		return fmt.Errorf("释放默认资源失败: %w", err)
	}

	// 1b. 解析前端资源清单（兼容 Vite manifest.json；缺失时回退到 /static 前缀）。
	frontendResolver, err := assets.Load(assets.Config{
		BasePath:     base,
		ManifestPath: cfg.String("frontend.manifest", assets.DefaultManifestPath),
		SourceDir:    cfg.String("frontend.source_dir", assets.DefaultSourceDir),
		BaseURL:      cfg.String("frontend.base_url", assets.DefaultBaseURL),
		FallbackURL:  cfg.String("frontend.fallback_url", assets.DefaultFallbackURL),
		DevServer:    cfg.String("frontend.dev_server", ""),
	})
	if err != nil {
		return fmt.Errorf("加载前端资源清单失败: %w", err)
	}
	webman.Set(frontendResolver)

	// 2. 打开 SQLite 数据库。
	dbPath := database.ResolvePath(base, cfg.String("database.path", "storage/database.sqlite"))
	db, err := database.Open(dbPath)
	if err != nil {
		return err
	}

	// 3. 缓存管理器（memory | file | database）。
	cacheMgr, err := newCacheManager(db, base, cfg)
	if err != nil {
		return err
	}
	webman.Set(cacheMgr)

	// 4. 业务服务。
	ev := app.Events()
	authSvc := services.NewAuth(db)
	articles := services.NewArticles(db, ev, logger)
	categories := services.NewCategories(db)
	tags := services.NewTags(db)
	pages := services.NewPages(db)
	settings := services.NewSettings(db)
	settings.SetCache(cacheMgr)

	audit := services.NewAudit(db)
	notifications := services.NewNotifications(db, ev)

	rememberDays := cfg.Int("session.remember_days", 30)
	if rememberDays < 1 {
		rememberDays = 30
	}
	remember := services.NewRemember(db, time.Duration(rememberDays)*24*time.Hour)
	remember.SetCookieConfig(services.CookieConfig{
		Name:     cfg.String("session.remember_cookie", "wmcms_remember"),
		Path:     cfg.String("session.cookie_path", "/"),
		Secure:   cfg.Bool("session.secure", false),
		SameSite: sameSiteFromConfig(cfg.String("session.same_site", "lax")),
	})

	sessionTTL := time.Duration(cfg.Int("session.lifetime", 7200)) * time.Second
	sessions := services.NewSessions(db, sessionTTL)

	authOpts := middleware.AuthOptions{
		RememberCookie: remember.CookieConfig().Name,
		Secure:         remember.CookieConfig().Secure,
		SameSite:       remember.CookieConfig().SameSite,
		CookiePath:     remember.CookieConfig().Path,
	}

	uploadsDir := database.ResolvePath(base, cfg.String("database.uploads_path", "storage/uploads"))
	media := services.NewMedia(db, uploadsDir, cfg.Int("database.media_max_mb", 5))

	queue := services.NewQueue(db, logger, services.QueueConfig{
		Name:        cfg.String("queue.name", "default"),
		MaxAttempts: cfg.Int("queue.max_attempts", 3),
		RetryDelay:  time.Duration(cfg.Int("queue.retry_delay_seconds", 10)) * time.Second,
		MaxBackoff:  time.Duration(cfg.Int("queue.max_backoff_seconds", 3600)) * time.Second,
	})

	// 5. 队列任务处理器、实时通道、事件监听器与定时任务内核。
	products := services.NewProducts(db)
	var enqueue services.EnqueueInquiry
	var mailer jobs.InquiryMailer
	if cfg.Bool("mail.enabled", false) {
		enqueue = jobs.InquiryDispatcher(queue)
		smtp := services.SMTP{Host: cfg.String("mail.host", ""), Port: cfg.Int("mail.port", 587), User: cfg.String("mail.username", ""), Password: cfg.String("mail.password", ""), From: cfg.String("mail.from", ""), To: cfg.String("mail.to", "")}
		mailer = plugins.Mail{DB: db, Recipients: smtp.To, Receipts: extensions.Enabled["receipts"], Chinese: cfg.String("mail.receipt_zh", "已收到咨询 {number}。我们将尽快联系您。"), English: cfg.String("mail.receipt_en", "We have received your inquiry {number}. We will contact you soon."), Deliver: smtp.Deliver}
	}
	inquiries := services.NewInquiries(db, enqueue)
	if extensions.Enabled["dispatch"] {
		rules, e := plugins.Rules(cfg.String("plugins.rules", ""))
		if e != nil {
			return e
		}
		inquiries.Dispatch = plugins.Dispatcher(rules, extensions.Enabled["crm"])
	}
	webman.Set(products)
	if extensions.Enabled["antispam"] {
		inquiries.Spam = plugins.SpamFilter(cfg.String("plugins.spam", ""))
	}
	webman.Set(inquiries)
	jobs.RegisterAll(queue, articles, inquiries, mailer)
	hub := realtime.NewHub()
	realtimeHandler := realtime.NewHandler(hub)
	listeners.Register(ev, logger, hub)
	pruneDays := cfg.Int("queue.prune_after_days", 7)
	if pruneDays < 1 {
		pruneDays = 7
	}
	kernel := schedule.New(articles, queue, time.Duration(pruneDays)*24*time.Hour)

	backup := services.NewBackups(db, database.ResolvePath(base, cfg.String("cms.backup_dir", "storage/backups")), max(1, cfg.Int("cms.backup_days", 30)))
	webman.Set(backup)
	kernel.Trade(inquiries, notifications, time.Duration(max(1, cfg.Int("cms.basket_hours", 24)))*time.Hour, backup, cfg.Bool("cms.backup_daily", false))
	// 6. 注册到 webmango 容器，供路由、处理器、CLI 命令与自定义进程解析。
	sitePath := func(key string) string {
		p := cfg.String("plugins."+key, "")
		if p == "" {
			return ""
		}
		return database.ResolvePath(base, p)
	}
	kernel.Operations(inquiries, notifications, backup, extensions.Enabled["operations"], extensions.Enabled["sitebackup"], base, uploadsDir, sitePath("site_dir"), sitePath("mirror"))
	webman.Set(&plugins.SecondFactor{DB: db, Accounts: cfg.String("plugins.accounts", "")})
	webman.Set(&plugins.Integrations{SyncURL: cfg.String("plugins.sync_url", ""), ApplyPrice: services.ApplyERPPrice, AIURL: cfg.String("plugins.ai_url", ""), AIKey: cfg.String("plugins.ai_key", ""), Model: cfg.String("plugins.ai_model", ""), ERPURL: cfg.String("plugins.erp_url", ""), ERPKey: cfg.String("plugins.erp_key", ""), ChatURL: cfg.String("plugins.chat_url", "")})
	extensions.DB = db
	webman.Set(&services.Access{DB: db})
	webman.Set(&services.Videos{DB: db, Dir: filepath.Join(uploadsDir, "videos"), FFmpeg: cfg.String("plugins.ffmpeg", "ffmpeg")})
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
	webman.Set(audit)
	webman.Set(notifications)
	webman.Set(remember)
	webman.Set(sessions)
	webman.Set(hub)
	webman.Set(realtimeHandler)

	// 7. 视图渲染器与处理器（前端资源 URL、Inertia 版本与协议开关来自 config/frontend.yaml）。
	viewDir := cfg.String("view.dir", "resources/views")
	frontendVersion := strings.TrimSpace(cfg.String("frontend.version", ""))
	if frontendVersion == "" {
		frontendVersion = frontendResolver.Version()
	}
	renderer := render.New(base, viewDir, !cfg.Bool("app.debug", false), settings, pages, notifications,
		render.WithAssets(frontendResolver),
		render.WithFrontendVersion(frontendVersion),
		render.WithInertia(cfg.Bool("frontend.inertia.enabled", true)),
		render.WithInertiaRootID(cfg.String("frontend.inertia.root_id", "app")),
	)
	webman.Set(renderer)

	webman.Set(site.New(renderer, articles, categories, tags, pages, settings, media, logger, products, inquiries, notifications, cfg.String("cms.public_url", ""), cfg.String("cms.whatsapp", "")))
	webman.Set(api.New(db, articles, categories, tags, pages, settings, Version))
	webman.Set(admin.New(renderer, authSvc, articles, categories, tags, pages, settings, media, queue, ev, logger, Version,
		remember, sessions, audit, notifications, authOpts, products, inquiries))
	return nil
}

// newCacheManager 按配置创建缓存存储驱动（cache.Manager 由调用方注册到容器）。
func newCacheManager(db *sql.DB, base string, cfg *webman.Config) (*cache.Manager, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.String("cache.driver", "file")))
	prefix := cfg.String("cache.prefix", "wmcms:")
	ttl := time.Duration(cfg.Int("cache.default_ttl_seconds", 300)) * time.Second
	if ttl < 0 {
		ttl = 0
	}
	var store cache.Store
	switch driver {
	case "memory":
		store = cache.NewMemoryStore()
	case "database", "sqlite":
		s, err := cache.NewSQLiteStore(db, cfg.String("cache.table", "cache"))
		if err != nil {
			return nil, err
		}
		store = s
	case "file":
		cachePath := cfg.String("cache.path", "runtime/cache")
		var dir string
		if strings.EqualFold(filepath.ToSlash(cachePath), "runtime/cache") {
			// 默认目录随 runtime_path 移动，便于测试隔离与多实例部署。
			dir = database.ResolvePath(base, filepath.Join(cfg.String("app.runtime_path", "runtime"), "cache"))
		} else {
			dir = database.ResolvePath(base, cachePath)
		}
		s, err := cache.NewFileStore(dir)
		if err != nil {
			return nil, err
		}
		store = s
	default:
		return nil, fmt.Errorf("不支持的缓存驱动: %s（可选 memory、file、database）", driver)
	}
	return cache.NewManager(store, driver, prefix, ttl), nil
}
