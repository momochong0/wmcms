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
- **数据库变更**：新增迁移追加到 `database/migrations/migrations.go`（含 `Up` 与 `Down`，保证可回滚），不要修改已发布迁移的语义；种子数据保持幂等。当前共 11 个迁移（含平台表 `cache`/`admin_sessions`/`remember_tokens`/`audit_logs`/`notifications` 与 `articles.deleted_at`）。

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

## 外贸扩展与插件（第八次迁移）

- 先备份，再在停写窗口执行 wmcms migrate。迁移 20261223_000008 兼容原产品与询盘，回滚会丢弃新增数据。自定义主题请合并本次新旧模板。勿在生产库做回滚演练。
- 管理员通过 /admin/plugins 查看 9 个编译期内置插件的状态与入口。配置文件 config/plugins.yaml 对应 .env.example 的 PLUGIN_* 开关，修改后同步重启 HTTP、队列与调度进程。停用插件保留数据。自动分配与客户回执默认关闭。
- /contact 与 /en/contact 可不选品咨询。询盘和咨询均支持 5 MB 内的单个 PDF、JPEG 或 PNG，附件保存在数据库中，仅在受限的询盘详情下载。/admin/inquiries 支持条件筛选、到期视图与当前数据范围 CSV 导出。PLUGIN_DISPATCH 开启后优先匹配同邮箱最近负责人，否则按在职销售编号轮转。
- 开启 MAIL_ENABLED 后 MAIL_INQUIRY_TO 可用英文逗号分隔，另通知投递时已分配的在职负责人。PLUGIN_RECEIPTS 开启后才发客户回执，文案见 config/mail.yaml，{number} 替换为编号。成功投递按收件人记录，重试跳过已有成功记录。仅用模拟邮件测试。
- /admin/batch 预览或导入最多 500 条 UTF-8 CSV 基础产品数据，每批 2 MB 内，新增草稿，重复 SKU 整批回滚；支持按编号批量变更发布状态。基础 CSV 不含相册、分类、独立规格及扩展字段，不可用于完整备份。
- 产品编辑器可设置外贸字段、中英文 SEO、英文技术参数、独立规格与短地址。规格行格式为 规格|SKU|起订量|参考价格|交期。旧地址保留并永久跳转，避免将旧地址再次分配给其他产品。
- /admin/documents 管理公开 PDF 及产品关联资料，/downloads 和 /en/downloads 展示。/admin/blocks 按语言、栏目和短地址维护中英文内容，英文首页 /en，新闻 /en/articles，搜索 /en/search，内容路径 /info/{kind}/{slug} 可带 /en 前缀。/admin/analytics 显示累计统计。客户详情 /admin/clients/{询盘编号} 按邮箱展示历史、等级、标签和负责人。/admin/inquiries/{id}/quote 保存文本报价版本。
- 停写后运行 wmcms site:backup --to NEW_DIR，使用 wmcms site:restore --from DIR --to NEW_DIR 恢复到独立新目录，目标父目录须存在。包含 site.sqlite、uploads、config 和 resources，未包含 .env、程序及外部服务。单独保管环境变量与程序版本，限制备份目录访问。成功标记为 COMPLETE。恢复仅暂存文件，使用前按目标站配置数据库和上传路径。原 db:backup 及每日自动备份仍仅处理数据库。

- 产品编辑页可按新 SKU 复制为草稿，复制时清空短地址与独立规格配置。/compare 和 /en/compare 通过重复的 id 参数比较 1 至 4 款已发布产品。询盘列表提供跟进计数，详情提供管理员投递记录。已保存报价可通过 ?version=编号 查看打印版，追加 &pi=1 打印形式发票。金额、合计和条款由业务员手工填写，使用浏览器另存为 PDF。

- PLUGIN_QUALITY 默认开启，管理员使用 /admin/quality 查看在售产品中英文标题重复、缺少摘要和主图以及逐字段翻译覆盖率。同栏目与短地址的双语已发布内容会自动关联并进入站点地图。

- 启用自动分配时，优先选择已启用客户插件中指定的在职负责人，其次沿用同邮箱最近的有效负责人，再按 TRADE_ASSIGN_RULES 顺序匹配，最后轮转。规则样例 country:Canada=12;sku:ABC=13;category:5=14;language:en=15，等号右侧是已启用的业务员或管理员编号，分类匹配产品直接分类。营销报表 /admin/analytics 支持 start、end 两个 UTC 日期和 export=1。每个询盘维度展示最多 100 项，事件展示最多 200 项。

- 第九次迁移 20261224_000009 包含产品版本与回收站、内容快照触发器、联系人映射、回执和审核。恢复统一生成草稿。产品变更保持版本递增。插件配置见 config/plugins.yaml，管理员入口 /admin/plugins。外部统计、站点镜像、自动分单、防垃圾、表单扩展、客户回执默认关闭。新增测试见 tests/feature/workflows_test.go，禁止实际投递或加载真实广告。

- factor、assistant、transfer 均默认停用，所有接口配置与动态验证码密钥不能注入模板。外部系统测试使用 httptest 本地 TLS 服务。

- 第十次迁移 20261225_000010。/admin/access、/admin/erp、/admin/studio、/admin/locales、/admin/videos 限管理员。可动态停用的插件在路由使用 plugins.Gate，在请求中使用 plugins.Active。声明式公告包不得执行代码。新配置 PLUGIN_STUDIO、PLUGIN_LOCALES、PLUGIN_VIDEOS、VIDEO_FFMPEG、TRADE_ERP_SYNC_URL、HTTP_BODY_LIMIT 见 README 与 .env.example。测试使用本地模拟 ERP 和可选隔离 Chrome，详见 tests/feature/commerce_test.go。

- 迁移 20261226_000011 固定主站，所有可视化页面读写均须限定 primary_store。/admin/seo 和 /admin/mail-copies 仅管理员。词典和 SEO 通过 PLUGIN_LOCALES 控制，邮件匹配地区语言后回退基础语言，禁止真实投递测试。
