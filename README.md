# wmcms

基于 [webmango](https://github.com/momochong0/webmango) 的 Go 内容管理系统（CMS）与应用骨架，沿用 `laravel/go` 风格的工程分层（`bootstrap/`、`routes/`、`handlers/`、`services/`、`commands/`、`jobs/`、`events/`、`listeners/`、`database/`、`resources/`、`tests/`）。

webmango 提供常驻内存的 HTTP/进程内核、路由、中间件、会话、模板、日志、事件与 CLI；wmcms 作为「本项目的扩展」，在它之上提供文章/分类/标签/页面、媒体库、站点设置、后台管理、SQLite 迁移、队列与定时发布等完整业务能力。

## 快速开始

要求：Go 1.27+（`go.mod` 声明 `go 1.27`）。无需 CGO，SQLite 驱动为纯 Go 的 `modernc.org/sqlite`。

```bash
# 依赖下载（国内可加代理）
# $env:GOPROXY='https://mirrors.aliyun.com/goproxy/,direct'

go build -o wmcms.exe ./cmd/wmcms

# 初始化：迁移、创建管理员、写入中文示例内容
./wmcms.exe install --demo

# 前台启动（默认 http://0.0.0.0:8787）；加 -d 后台运行
./wmcms.exe start
```

- 前台站点：<http://127.0.0.1:8787/>
- 后台入口：<http://127.0.0.1:8787/admin>（示例管理员见 `install` 输出；未传 `--email/--password` 时默认 `admin@example.com` 并打印随机密码）
- 健康检查：`GET /api/v1/health`
- 其余进程管理命令由 webmango 提供：`start [-d] [--workers N] [--listen ADDR]`、`stop`、`restart`、`reload`、`status`、`route:list`、`version`。

`install` 可重复执行：只执行未应用的迁移，仅在用户表为空时创建管理员，`--demo` 种子按 slug 幂等。

## 目录结构

```
cmd/wmcms/              可执行入口（匿名导入 processes，调用 wmcms.Run）
wmcms.go                根包：CLI 分发 Run/Dispatch（应用命令 + 委托 webmango）
bootstrap/              应用装配：定位根目录、加载 .env、打开 DB、注册服务/路由/处理器
commands/               应用命令（install/migrate*/db:seed/user:*/queue:*/schedule:*）
config/                 12 份 YAML 配置（app/server/log/middleware/exception/session/
                        static/view/process/database/cms/queue）
routes/                 路由声明：web / api / admin 与统一 Fallback
handlers/
  site/                 前台页面、Feed、Sitemap、Robots、媒体读取
  api/                  /api/v1 JSON 接口
  admin/                后台管理（登录、仪表盘、文章、分类、页面、媒体、设置、资料）
  render/               页头 + 页面 + 页脚布局拼接、公共模板数据、分页
middleware/             安全响应头、CSRF、登录认证、管理员权限、Flash、当前用户
services/               业务层：认证、文章、分类、标签、页面、设置、媒体、队列
models/                 数据模型、辅助方法、slug 生成
database/
  database.go           SQLite 打开与连接配置
  migrations/           4 个迁移（users / categories+tags / articles / pages+media+settings+jobs）
  seeders/              中文示例内容（4 分类、6 标签、7 文章、3 页面）
events/ listeners/      领域事件与监听器
jobs/                   队列任务定义与处理器（article.publish）
schedule/               定时任务内核（publish-scheduled、prune-failed-jobs）
processes/              webmango 自定义进程（queue、schedule）
resources/
  embed.go              内嵌并释放默认模板与静态资源（不覆盖已有文件）
  views/public|admin/   模板
  public/static/        site.css / admin.css / admin.js
tests/feature/           HTTP 端到端测试（公开站点、API、认证、后台 CRUD、定时发布）
storage/                运行时生成：SQLite 数据库与上传文件（已忽略）
runtime/                运行时生成：日志、会话、PID（已忽略）
```

## 应用命令

| 命令 | 说明 |
| --- | --- |
| `install [--email] [--password] [--name] [--role] [--demo]` | 迁移 + 首个管理员 + 可选示例数据；可重复执行 |
| `migrate` | 执行未应用的迁移 |
| `migrate:status` | 表格输出 VERSION / NAME / STATUS / BATCH / APPLIED_AT |
| `migrate:rollback [--steps N]` | 按批次回滚最近 N 个批次（默认 1） |
| `db:seed` | 写入示例内容（幂等） |
| `user:create --email EMAIL [--password] [--name] [--role]` | 创建后台用户；密码为空则随机生成并打印；角色默认 editor |
| `user:password --email EMAIL [--password]` | 重置指定用户密码 |
| `queue:work [--once] [--queue NAME] [--sleep DURATION]` | 消费队列；`--once` 最多处理一条后退出 |
| `schedule:run` | 立即执行一轮全部定时任务（任一失败返回退出码 1） |
| `schedule:list` | 列出全部定时任务 |
| `help` / `--help` / `-h` | 应用命令 + 框架命令摘要 |

未命中的命令名（`start/stop/restart/reload/status/route:list/version/make:*`）以及 worker 内部模式（`WEBMANGO_ROLE` 非空或 `__worker`）原样交给 `webman.Main`。

## 环境变量

可写入根目录 `.env`（启动时由 `bootstrap.LoadEnv` 加载，不覆盖已有环境变量；模板见 `.env.example`）。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_ENV` / `APP_DEBUG` / `APP_URL` | `production` / `false` / — | 应用环境、调试模式、站点地址 |
| `APP_LISTEN` | `http://0.0.0.0:8787` | HTTP 监听地址（`config/server.yaml`） |
| `SESSION_SECRET` | 开发用默认值 | 会话 Cookie HMAC 密钥，生产必须修改 |
| `DATABASE_PATH` | `storage/database.sqlite` | SQLite 文件路径 |
| `UPLOADS_DIR` | `storage/uploads` | 媒体库上传目录 |
| `RUNTIME_PATH` / `LOG_DIR` / `SESSION_PATH` | `runtime` 及其子目录 | 运行时、日志、文件会话目录 |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` / `ADMIN_NAME` | `admin@example.com` / 随机 / `管理员` | `install` 创建管理员的默认值 |
| `WMCMS_BASE_PATH` | 自动探测（cwd 或可执行文件目录含 `config/app.yaml`） | 应用根目录 |

## 路由概览

**公开站点**

- `GET /`、`/articles`（`?sort=newest|oldest|popular&page=`）、`/search?q=`
- `GET /category/{slug}`、`/tag/{slug}`、`/article/{slug}`、`/page/{slug}`
- `GET /feed.xml`、`/sitemap.xml`、`/robots.txt`
- `GET /media/{filename}`（仅允许数据库登记的 32 位十六进制文件名，`Cache-Control: public, max-age=604800`）
- 未知路径返回站点风格 404。

**JSON API（只读）**

- `GET /api/v1/health`：数据库可用时 `200` `{"data":{"status":"ok","service":"wmcms","version":"1.0.0","database":"ok","time":...}}`；不可用时 `503` `degraded`。
- `GET /api/v1/articles`：`page`（≥1）、`per_page`（1–50，默认 10）、`sort=newest|oldest|popular`、`q`（≤100 字符）、`category`、`tag`；响应含 `data` 与 `meta{page,per_page,total,total_pages,sort}`，文章内嵌标签。
- `GET /api/v1/articles/{slug}`、`/categories`、`/tags`、`/pages/{slug}`、`/settings`（仅公开设置键）。
- 草稿、定时未到期内容在 API 中不可见；`/api` 前缀下的 404/405 返回 JSON。

**后台（`/admin`）**

- 页面：登录、仪表盘、文章 / 分类 / 页面 CRUD、媒体库上传与删除、站点设置、个人资料与修改密码。
- 所有写操作先经 CSRF 中间件；`RequireAuth` 保护整个后台（未登录页面请求 302 到 `/admin/login?next=...`，`Accept: application/json` 或 `/api` 返回 401 JSON）；站点设置额外要求 `RequireAdmin`。
- 表单校验失败返回 `422` 并保留输入与字段错误；成功使用 `303` + 一次性 Flash；登录后仅允许站内 `next` 跳转。
- 文章状态：`draft`、`published`、`scheduled`；`published` 的发布时间默认当前时间，改为立即发布时不会保留未来的定时时间；标签支持 `,`、`，`、`、`、换行分隔；空摘要自动从正文提取；slug 冲突自动追加 `-2`、`-3`…，纯中文标题回退为 `article-<8 位哈希>`。
- 独立页面：已发布且勾选「显示在导航」时出现在前台主导航。

## 认证与安全

- 密码哈希：PBKDF2-HMAC-SHA256，120,000 次迭代，随机 16 字节盐，格式 `pbkdf2-sha256$<iter>$<salt>$<key>`；未知邮箱同样执行一次哈希以防计时枚举。
- 会话：文件存储，HMAC 签名 Cookie；登录时清空旧会话数据并轮换 CSRF 令牌。
- CSRF：会话内 64 位十六进制令牌，表单隐藏字段 `csrf_token` 或请求头 `X-CSRF-Token` 均可。
- 全局安全响应头：`X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`、`Referrer-Policy: strict-origin-when-cross-origin`。
- 媒体上传：按内容嗅探仅接受 JPG/PNG/GIF/WebP，随机文件名，限制大小（默认 5 MB）。
- 后台页面带 `noindex,nofollow`；`robots.txt` 禁止抓取 `/admin` 与 `/api/`。

## 队列与定时发布

- 队列由 SQLite `jobs` 表驱动，支持队列名、延迟执行（`available_at`）、最大尝试次数与线性退避（第 n 次失败后等待 `retry_delay_seconds * n` 秒）、panic 捕获、失败记录保留与清理。
- `article.publish` 任务把到期的定时文章改为 `published`（保留原定发布时间并触发 `events.ArticlePublished`）。
- `schedule` 内核包含两项任务：
  - `publish-scheduled`：扫描 `status=scheduled` 且 `published_at <= now` 的文章，派发 `article.publish` 任务；
  - `prune-failed-jobs`：清理超过 `queue.prune_after_days` 天的失败任务。
- `config/process.yaml` 默认启用 `queue` 与 `schedule` 两个自定义进程，由 `wmcms start` 一并拉起；也可手动运行 `schedule:run` / `queue:work --once`。

## 配置说明

- 配置值支持 `${ENV:default}` 占位符，由 webmango 配置加载器解析。
- `config/middleware.yaml` 全局中间件顺序：`security_headers`、`static`、`cors`、`access_log`、`body_limit`。
- `config/view.yaml` 的视图目录为 `resources/views`；模板采用「header + page + footer」三段分别渲染后拼接，模板函数仅提供 `json/upper/lower/title/join/date/safeHTML`。
- `resources.Ensure` 会把内嵌的默认模板与静态资源补全到 `resources/views` 与 `resources/public/static`（已存在的文件不覆盖，便于定制主题）。
- 上传与数据库默认位于 `storage/`，可在配置或环境变量中覆盖。

## 测试

```bash
go test ./... -count=1
go vet ./...
gofmt -l .
```

测试覆盖：

- `bootstrap`：`.env` 解析与不覆盖既有变量、`BasePath`；
- `models`：slug 生成/哈希回退、状态与角色辅助方法；
- `database`：迁移/幂等/状态/回滚、示例种子幂等；
- `services`：密码哈希与校验、用户生命周期、队列成功/重试退避/失败/panic/清理；
- `commands`：命令注册与帮助、参数解析、随机密码、各 CLI 命令输出与幂等；
- 根包：CLI 分发（help、worker 模式、框架命令委托、应用命令拦截与绝对路径 base）；
- `tests/feature`：以临时目录隔离数据库/运行时/会话/上传，使用 `httptest.NewRecorder` 直接驱动 `app.ServeHTTP`，覆盖公开站点、Feed/Sitemap/Robots/静态资源、API、登录/CSRF/权限/退出、分类/文章/页面/设置 CRUD、媒体上传与访问、修改密码、定时发布端到端。

> feature 测试与命令测试会调用 `webman.BuildApp`（替换进程级全局配置/容器/日志），因此不要在这些包中使用 `t.Parallel()`。

## 设计对照

| laravel/go 习惯 | wmcms（webmango 扩展） |
| --- | --- |
| `bootstrap/app.php` | `bootstrap/app.go`：`Options/OptionsAt` 返回 `webman.Options`，`Setup` 装配服务与处理器 |
| `artisan` 命令 | `commands` 包自注册命令 + 根包 `Dispatch` 拦截；其余交给 webmango CLI |
| `routes/web.php`、`api.php` | `routes/web.go`、`api.go`、`admin.go`，入口 `routes.Register` |
| Controller / Service / Model | `handlers/*` + `services` + `models`（无 ORM，直接使用 `database/sql`） |
| Migration / Seeder | `database/migrations`、`database/seeders`，由 `migrate*` 与 `db:seed` 驱动 |
| Queue Job / Scheduler | `jobs`、`services.Queue`（SQLite 队列）、`schedule.Kernel` + `processes` 自定义进程 |
| Events / Listeners | `events`、`listeners`（`UserLogin`、`SettingsUpdated`、`ArticlePublished` 等） |
| Blade 模板 | `resources/views` + webmango 模板引擎（三段拼接布局） |
| Feature Tests | `tests/feature`（进程内 HTTP 测试，无需真实端口） |

## 已知限制

- API 目前只读；后台写入仅通过 HTML 表单完成。
- 正文按可信 HTML 原样渲染（适合单管理员/小团队站点），未集成富文本清洗或 Markdown 编辑器。
- 会话存储为本地文件，多机部署需要改为共享存储；队列与调度也基于单机 SQLite。
- 中文标题无法直接生成 ASCII slug，会回退为哈希形式；如需可读英文 slug 请在后台手动填写。
- 媒体库仅支持图片，不含缩略图裁剪。
