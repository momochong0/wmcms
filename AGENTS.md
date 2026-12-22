# AGENTS.md

面向在本仓库工作的 AI/人类协作者的说明。

## 项目定位

- `wmcms` 是独立 Go 模块（`github.com/momochong0/wmcms`），以 `github.com/momochong0/webmango/go` v0.2.0 为框架，作为其上的扩展应用。
- 框架仓库位于 `../wmcms`（GitHub `momochong0/webmango`），除非任务明确要求，不要修改框架仓库；需要框架能力时优先在 wmcms 内组合或向框架最小化提议。
- 数据层为纯 Go SQLite（`modernc.org/sqlite`），无 CGO；自研泛型轻量 ORM 位于 `database/orm`（`Repository[T]`/`Query`、字段映射、软删除、钩子、事务与字符串主键支持），新业务优先经 ORM 或服务访问数据。
- 平台扩展包：`cache`（memory/file/database 驱动与 `Manager`）、`validation`（Laravel 风格规则与中文消息、`Extend`/`WithRule` 自定义规则、`Form`/`NewRequest` 表单请求与 `Errors`）、`assets`（兼容 Vite 的清单解析、回退与内容哈希构建）、`inertia`（协议协商/版本冲突/部分刷新/data-page 注入）、`realtime`（`Hub` 主题 Pub/Sub、WebSocket 与 SSE 处理器）。

## 常用命令

```bash
go build -o wmcms.exe ./cmd/wmcms
go test ./... -count=1
go vet ./...
gofmt -l .            # 应无输出；提交前 gofmt -w .
```

依赖下载可能需要设置 `GOPROXY=https://mirrors.aliyun.com/goproxy/,direct`。
PowerShell 下看中文输出可先执行 `[Console]::OutputEncoding=[Text.Encoding]::UTF8`。

## 架构约定

- **入口与 CLI**：可执行入口在 `cmd/wmcms/main.go`；根目录 `wmcms.go` 是 `package wmcms` 的分发层，不能同时放 `package main`。
- **命令**：在 `commands/` 各文件 `init()` 中 `Register`。`Dispatch` 先处理 worker 模式与 help，再匹配已注册命令；其余委托 `webman.Main`。命令输出统一走 `commands.Output` / `commands.ErrorOutput`（测试可重定向），不要直接 `fmt.Println`。平台命令含 `about`/`user:list`/`key:generate`/`session:cleanup`/`cache:*`/`media:prune`/`assets:build`/`queue:stats|failed|retry|forget|flush` 与 `make:*` 生成器；`assets:build` 支持 `--source/--output/--manifest`，默认读取 `config/frontend.yaml`；生成器名称仅允许 ASCII 字母、数字与 `- _ : .`，生成 Go 文件自动 `go/format` 且已存在默认不覆盖（`--force` 覆盖）。
- **装配**：`bootstrap.Setup` 只装配依赖，不执行迁移。`bootstrap.OptionsAt(base)` 不读 `.env`，测试用它 + `t.Setenv` 隔离目录；生产入口 `bootstrap.Options()` 会先加载 `.env`（不覆盖已有环境变量）。服务与平台组件通过 `webman.Set` 注册，可按类型 `webman.Resolve` 后注册路由。
- **配置**：新增配置写在 `config/*.yaml`，读取统一用 `app.Config()`，敏感/可覆盖项使用 `${ENV:default}`。不要在代码中硬编码路径。前端资源与 Inertia 配置在 `config/frontend.yaml`（`source_dir`/`output_dir`/`manifest`/`base_url`/`fallback_url`/`dev_server`/`version`/`inertia.enabled`/`inertia.root_id`，对应 `FRONTEND_*` 环境变量）。
- **缓存**：`cache.Manager` 支持 `memory`/`file`/`database`（SQLite `cache` 表，由迁移创建）并按 `config/cache.yaml` 配置；热数据使用 `Remember[T]`/`Set` 并在写入或变更时 `Forget` 失效（设置服务缓存 `settings:all` 已接入缓存，注意缓存键自动加 `cache.prefix` 前缀，`cache:stats`/`cache:clear` 直接操作同一 Manager）。
- **路由**：`routes/web.go`、`api.go`、`admin.go` 声明，`routes.Register` 从容器解析处理器。新增受保护后台路由放入 `admin` 受保护子组；管理员专属再叠加 `RequireAdmin`。公开 `/ws` 挂 `AuthDeps.OptionalAuth` 以识别已登录用户频道；后台 `/admin/ws` 使用 `RequireAuth`；`/api/v1/stream` 仅公开 SSE。
- **处理器**：HTTP 处理器只做参数解析、调用服务、渲染或重定向；业务校验与数据访问放在 `services/`。后台表单校验失败返回 422 并保留输入，成功用 303 + `middleware.Flash`；写操作不要绕过 CSRF 中间件。敏感写操作通过 `h.recordAudit`/`Audit.Record` 记录审计，需要通知时调用 `Notifications.Notify`（触发 `notification.created` 并广播 `user:<id>`）。
- **会话与认证**：会话跟踪由 `services.Sessions` 管理（`admin_sessions` 表，`middleware.SessionTrackingID`/`BindSession` 存取跟踪 ID），`RequireAuth` 每次请求 `Touch` 校验撤销/空闲超时并刷新活动时间；「记住我」由 `services.Remember` 管理（`remember_tokens` 只存哈希、一次性轮换），仅安全方法自动登录；登出、强制下线、改密、CLI 重置密码需撤销关联会话与记住我令牌。
- **模板与前端渲染**：`handlers/render` 将 `partials/header + page + partials/footer` 分段渲染后拼接；`New` 通过 `Option`（`WithAssets`/`WithFrontendVersion`/`WithInertia`/`WithInertiaRootID`）接入 `assets.Resolver` 与 `inertia`。公共模板数据包含 `Styles`/`Scripts`/`InertiaVersion`，默认模板用 `{{ range .Styles }}`/`{{ range .Scripts }}` 输出资源，不在模板硬编码 `/static/*`。启用 Inertia 时普通页面注入 `<div id="app" data-page="...">` 并设置 `Vary: X-Inertia`；带 `X-Inertia: true` 的 GET 返回页面 JSON（`X-Inertia: true`），版本不一致返回 `409` + `X-Inertia-Location`，支持 `X-Inertia-Partial-Component/Data/Except` 过滤（组件默认 `public/<page>`、`admin/<page>`、`auth/<page>`，可用 render.Data 的 `InertiaComponent` 覆盖）。`Renderer` 注入 `UnreadCount`（登录后按当前用户计数）；当前用户 props 不包含邮箱。模板函数仅有 `json/upper/lower/title/join/date/safeHTML`；`*time.Time` 用模型上的 `.PublishedTime` / `.LastLoginTime` / `.DeletedTime` 辅助方法；map 缺失键会输出 `<no value>`，用 `{{ if }}` 或 `index` 处理。默认模板内嵌于 `resources/`，`resources.Ensure` 只补缺失文件、不覆盖已有文件。
- **服务与错误**：字段校验统一返回 `validation.Errors`（`services.ValidationErrors` 是它的类型别名），服务内优先用 `validation.Make` + `Labels`/`Messages`/`WithRule`（可复用 `validation.Extend`）并保留既有中文文案；新表单可经 `Form`/`NewRequest` 声明规则、文案、标签、数据与授权，未授权返回 `validation.ErrUnauthorized`。不存在返回 `services.ErrNotFound` 等哨兵错误，处理器用 `errors.Is` 映射 HTTP 状态。新增服务时在 `bootstrap.Setup` 中通过 `webman.Set` 注册并用 `webman.Resolve` 解析（需要类型化访问时）。
- **文章软删除与回收站**：`articles.deleted_at` 标记软删除，`services.Articles` 常规查询默认过滤已删除，回收站使用 `OnlyDeleted`/`GetByIDWithDeleted`/`Restore`/`ForceDelete`（彻底删除同时清理标签关联并写入 `article.force_delete` 审计）。
- **队列与调度**：任务名/负载结构体与处理器放在 `jobs/`，通过 `jobs.RegisterAll` 注册；失败重试为指数退避 `RetryDelay * 2^(attempts-1)` 封顶 `max_backoff_seconds`，失败任务由 `Failed`/`RetryFailed`/`RetryAllFailed`/`DeleteFailed`/`FlushFailed`/`PruneFailed` 及 `queue:*` 命令管理。定时任务定义在 `schedule/schedule.go`。`processes/` 中进程通过配置 `config/process.yaml` 启停。
- **实时**：`realtime.Hub` 是进程内 Pub/Sub，主题为 `public`、`admin`、`user:<id>`；`listeners` 将文章/用户/设置/通知事件广播到相应主题。新增实时事件时通过 Hub 发布并确保主题鉴权（`Handler.authorizeTopic`）不放宽。
- **数据库变更**：新增迁移追加到 `database/migrations/migrations.go`（含 `Up` 与 `Down`，保证可回滚），不要修改已发布迁移的语义；种子数据保持幂等。当前共 7 个迁移（含平台表 `cache`/`admin_sessions`/`remember_tokens`/`audit_logs`/`notifications` 与 `articles.deleted_at`）。

- **外贸询盘**：产品由登录用户在 /admin/products 管理，公开 /products 仅展示已发布产品。/inquiry 与 /inquiry/basket 写操作必须经过 CSRF。/admin/inquiries 允许管理员与 sales 业务员，业务员读写限本人名下，转交和邮件补发仅管理员。询盘快照与 inquiry.notify 通过 Queue.DispatchTx 同事务写入，任务只携带编号。邮件配置见 config/mail.yaml、.env.example 的 MAIL_*，默认关闭。测试通过 jobs.RegisterAll 注入模拟邮件服务，禁止向真实客户发信。

- **外贸扩展**：分类品牌模板在 /admin/catalog，/admin/products?translation=missing 筛选待翻译产品，英文产品和询价入口为 /en/products、/en/inquiry。/admin/customers 限管理员。config/cms.yaml 读取 APP_URL、TRADE_WHATSAPP、TRADE_BASKET_HOURS、BACKUP_DIR、BACKUP_DAILY、BACKUP_DAYS。调度执行询价篮清理、邮件任务恢复、到期提醒及可选每日备份。db:backup 与 db:restore --from FILE --to NEW_FILE 仅处理数据库，禁止覆盖恢复目标。

## 测试约定

- 单元/服务测试放在对应包内（`bootstrap`、`models`、`database`、`database/orm`、`cache`、`validation`、`assets`、`inertia`、`realtime`、`services`、`commands`、根包）。
- HTTP 端到端测试放在 `tests/feature`，复用 `tests/feature/harness_test.go` 的 `newTestEnv` 与 `testClient`（`httptest.NewRecorder` 直接调 `app.ServeHTTP`）。每个测试使用 `t.TempDir()` 隔离 `DATABASE_PATH/RUNTIME_PATH/LOG_DIR/SESSION_PATH/UPLOADS_DIR`（缓存默认随 `RUNTIME_PATH` 隔离）；`newTestEnv` 之前可用 `t.Setenv` 覆盖 `FRONTEND_MANIFEST`/`FRONTEND_INERTIA`/`FRONTEND_INERTIA_ROOT` 等验证前端资源与协议开关。
- 实时测试：SSE 用 `Stream` 并发写响应时需自建并发安全 ResponseWriter（含 `http.Flusher` 与互斥锁），配合可取消请求 Context；WebSocket 用 `httptest.NewServer(env.app)` + 手写握手验证真实升级与广播帧；参考 `tests/feature/realtime_test.go`。
- CLI 测试复用 `commands` 包 `isolateCmdEnv` 与 `DispatchRun`，生成器使用 `t.TempDir()` 作为 base，避免污染仓库；队列失败任务可通过未注册 job + `Queue.SetClock` 推进后 `WorkOnce` 制造。前端构建测试务必使用 `t.TempDir()` 且不要写入/提交 `resources/public/static/build/`。
- `webman.BuildApp` 会替换进程级全局配置/容器/日志，因此涉及它的测试**不要并行**（不要 `t.Parallel()`）。
- 需要断言 CLI 分发时替换根包 `delegateMain`，不要触发真实 `webman.Main`（它会 `os.Exit`）。
- 修改行为时同步更新/新增测试；提交前确保 `go test ./... -count=1`、`go vet ./...`、`gofmt -l .` 干净。

## 提交与产物

- 不提交构建产物与运行数据：`*.exe`、`storage/`、`runtime/`、`.env`、日志、SQLite 文件、`resources/public/static/build/`（见 `.gitignore`）。`.env.example` 需要维护。
- 代码注释与用户可见文案使用中文；文件保持 UTF-8 无 BOM；换行 LF（见 `.gitattributes`）。
- 文档（README/AGENTS/.env.example）随命令、配置、路由或环境变量的变化同步更新。
