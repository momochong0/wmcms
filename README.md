# wmcms

基于 [webmango](https://github.com/momochong0/webmango) 的 Go 内容管理系统（CMS）与应用骨架，沿用 `laravel/go` 风格的工程分层（`bootstrap/`、`routes/`、`handlers/`、`services/`、`commands/`、`jobs/`、`events/`、`listeners/`、`database/`、`resources/`、`tests/`）。

webmango 提供常驻内存的 HTTP/进程内核、路由、中间件、会话、模板、日志、事件与 CLI；wmcms 作为「本项目的扩展」，在它之上提供文章/分类/标签/页面、媒体库、站点设置、后台管理、SQLite 迁移、自研轻量 ORM、缓存、可扩展参数校验与表单请求、队列、定时发布、记住我/会话设备管理、操作审计、站内通知、WebSocket/SSE 实时推送，以及零 Node 依赖的前端资源清单构建与 Inertia 协议适配等能力。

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
commands/               应用命令（安装/迁移/种子/用户/队列/缓存/会话/媒体/前端构建/生成器）
config/                 15 份 YAML 配置（app/server/log/middleware/exception/session/
                        static/view/process/database/cms/cache/queue/frontend/mail）
routes/                 路由声明：web / api / admin 与统一 Fallback
handlers/
  site/                 前台页面、Feed、Sitemap、Robots、媒体读取
  api/                  /api/v1 JSON 接口
  admin/                后台管理（登录、仪表盘、文章/回收站、分类、页面、媒体、设置、资料、
                        审计日志、通知中心、登录会话）
  render/               页头 + 页面 + 页脚布局拼接、公共模板数据、Inertia 协商与 data-page 注入、分页
middleware/             安全响应头、CSRF、登录认证与「记住我」、会话跟踪校验、管理员权限、Flash
services/               业务层：认证、文章、分类、标签、页面、设置、媒体、队列、
                        会话跟踪、记住我、操作审计、站内通知
models/                 数据模型、辅助方法、slug 生成
database/
  database.go           SQLite 打开与连接配置
  orm/                  泛型轻量 ORM：Repository[T]/Query、字段映射、软删除、钩子、事务
  migrations/           8 个迁移（产品与询盘 + 基础表 + 平台表：cache/admin_sessions/remember_tokens/
                        audit_logs/notifications 与 articles.deleted_at）
  seeders/              中文示例内容（4 分类、6 标签、7 文章、3 页面）
cache/                  memory / file / database(SQLite) 缓存驱动与 Manager
validation/             Laravel 风格参数校验、可扩展规则（Extend/WithRule）、FormRequest 抽象与中文消息
assets/                 前端资源清单解析（兼容 Vite manifest）、回退前缀与零 Node 依赖的 assets:build
inertia/                纯协议 Inertia 适配（X-Inertia 协商、版本冲突 409、部分刷新、data-page 注入）
realtime/               进程内 Pub/Sub Hub、WebSocket 与 SSE 传输
events/ listeners/      领域事件、监听器（审计/实时广播等副作用）
jobs/                   队列任务定义与处理器（article.publish）
schedule/               定时任务内核（publish-scheduled、prune-failed-jobs）
processes/              webmango 自定义进程（queue、schedule）
resources/
  embed.go              内嵌并释放默认模板与静态资源（不覆盖已有文件）
  views/public|admin/   模板（后台含回收站、审计、通知、会话页面）
  public/static/        site.css / admin.css / admin.js（后台实时 WS 订阅与通知渲染）；build/ 为构建产物（已忽略）
tests/feature/          HTTP 端到端测试（公开站点、API、后台、认证、会话、实时等）
storage/                运行时生成：SQLite 数据库与上传文件（已忽略）
runtime/                运行时生成：日志、会话、缓存、PID（已忽略）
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
| `user:password --email EMAIL [--password]` | 重置指定用户密码（并撤销其已有登录会话） |
| `user:list` | 列出全部后台用户（角色、启用状态、最后登录时间） |
| `key:generate [--show]` | 生成新的 `SESSION_SECRET` 写入 `.env`；`--show` 仅打印不写入 |
| `session:cleanup` | 清理过期/撤销的登录会话与过期的「记住我」令牌 |
| `cache:clear` / `cache:stats` | 清空缓存 / 查看缓存驱动、前缀、默认 TTL 与条目数 |
| `media:prune [--dry-run]` | 清理上传目录中未登记的孤立图片并统计缺失文件记录 |
| `assets:build [--source DIR] [--output DIR] [--manifest FILE]` | 构建前端资源：按内容哈希输出并生成兼容 Vite 的 `manifest.json`（默认读取 `config/frontend.yaml`） |
| `queue:work [--once] [--queue NAME] [--sleep DURATION]` | 消费队列；`--once` 最多处理一条后退出 |
| `queue:stats` / `queue:failed [--page] [--per-page]` | 查看队列统计 / 分页查看失败任务 |
| `queue:retry --id ID \| --all` | 重新入队单条或全部失败任务（清零尝试次数） |
| `queue:forget --id ID` / `queue:flush --force` | 删除单条 / 清空全部失败任务记录 |
| `schedule:run` / `schedule:list` | 立即执行一轮定时任务 / 列出定时任务 |
| `about` | 显示版本、Go 环境、数据库、缓存与队列配置摘要 |
| `make:model\|service\|command\|job\|listener\|migration\|test\|controller\|middleware <Name> [--force]` | 生成对应骨架；名称支持 `snake_case`/`PascalCase` 等 ASCII 名称，已存在时默认不覆盖 |
| `help` / `--help` / `-h` | 应用命令 + 框架命令摘要与环境变量 |

未命中的命令名（`start/stop/restart/reload/status/route:list/version` 等）以及 worker 内部模式（`WEBMANGO_ROLE` 非空或 `__worker`）原样交给 `webman.Main`。

## 环境变量

可写入根目录 `.env`（启动时由 `bootstrap.LoadEnv` 加载，不覆盖已有环境变量；模板见 `.env.example`）。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_ENV` / `APP_DEBUG` / `APP_URL` | `production` / `false` / — | 应用环境、调试模式、站点地址 |
| `APP_LISTEN` | `http://0.0.0.0:8787` | HTTP 监听地址（`config/server.yaml`） |
| `SESSION_SECRET` | 开发用默认值 | 会话 Cookie HMAC 密钥，生产必须修改 |
| `CACHE_DRIVER` / `CACHE_PATH` | `file` / `runtime/cache` | 缓存驱动（`memory`/`file`/`database`）与文件缓存目录 |
| `CACHE_PREFIX` / `CACHE_TTL` | `wmcms:` / `300` | 缓存键前缀与默认过期秒数（`0` 为永不过期） |
| `SESSION_REMEMBER_DAYS` / `SESSION_REMEMBER_COOKIE` | `30` / `wmcms_remember` | 「记住我」有效天数与 Cookie 名 |
| `FRONTEND_SOURCE_DIR` / `FRONTEND_OUTPUT_DIR` / `FRONTEND_MANIFEST` | `resources/public/static` / `.../build` / `.../build/manifest.json` | 前端资源源目录、哈希输出目录与清单文件路径 |
| `FRONTEND_BASE_URL` / `FRONTEND_FALLBACK_URL` | `/static/build` / `/static` | 清单资源 URL 前缀与无清单/未命中时的回退前缀 |
| `FRONTEND_DEV_SERVER` | 空 | 可选开发服务器地址（如 `http://localhost:5173`），非空时将资源 URL 指向它 |
| `FRONTEND_VERSION` / `FRONTEND_INERTIA` / `FRONTEND_INERTIA_ROOT` | 空 / `true` / `app` | Inertia 资源版本覆盖（空则清单哈希，再回退 `dev`）、协议开关与首屏根节点 id |
| `DATABASE_PATH` | `storage/database.sqlite` | SQLite 文件路径 |
| `UPLOADS_DIR` | `storage/uploads` | 媒体库上传目录 |
| `RUNTIME_PATH` / `LOG_DIR` / `SESSION_PATH` | `runtime` 及其子目录 | 运行时、日志、文件会话目录 |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` / `ADMIN_NAME` | `admin@example.com` / 随机 / `管理员` | `install` 创建管理员的默认值 |
| `WMCMS_BASE_PATH` | 自动探测（cwd 或可执行文件目录含 `config/app.yaml`） | 应用根目录 |

## 外贸产品与询盘

已有站点先备份数据库，停止旧进程并使用新版本执行 `wmcms migrate`。第六个迁移 `20261221_000006` 新增 products、inquiry_baskets 和 inquiries 三张表。回滚按批次执行，会删除这些表及询盘通知任务。既有自定义主题需合并前后台导航及 site.css，使用哈希资源时重新执行 `assets:build`。

- 编辑和管理员在 `/admin/products` 新建或编辑产品，填写型号、唯一 SKU、起订量、单位、规格、交期、原产地与贸易条款。单位与可选规格每行一项，起订量适用于所有单位。草稿和下架产品不公开。
- 访客通过 `GET /products`、`GET /products/{id}` 选品，`POST /inquiry/basket` 加入、修改数量与单位或移除。相同产品版本、规格和单位合并，最多 50 项。询价篮与当前会话绑定。
- `GET /inquiry` 查看询价篮，`POST /inquiry` 提交姓名、邮箱、采购需求及可选公司、国家或地区。写操作需要 CSRF。产品版本变化需重新选品。重复提交同一版本返回原编号，不会清空新篮子。历史产品快照随询盘保存。
- 管理员和业务员可访问 `/admin/inquiries` 与 `/admin/inquiries/{id}`，列表支持 `?unsent=1`，详情通过 POST 到 `/{id}/status` 或 `/{id}/retry` 更新状态或补发通知（相对列表路径）。新询盘向管理员发送站内通知。
- `config/mail.yaml` 默认 `MAIL_ENABLED=false`。启用时配置 `MAIL_HOST`、`MAIL_PORT`（默认 587，465 为隐式 TLS，其余要求 STARTTLS）、`MAIL_USERNAME`、`MAIL_PASSWORD`、`MAIL_FROM` 和可逗号分隔的收件地址 `MAIL_INQUIRY_TO`。重启 HTTP 与队列进程，确保 queue 进程运行。团队邮件只含编号。可选回执发送给买家。
- 邮件任务 `inquiry.notify` 和询盘在同一事务内写入，SMTP 异常由队列按配置退避重试，最终失败可在详情重发。未启用时收到的询盘可在启用后手动补发。SMTP 接收后若本地状态更新失败，重试可能重复通知。

### 产品目录、客户与运维

第七个迁移 20261222_000007 在原产品和询盘表上追加字段，保留历史数据。更新前先备份，运行 `wmcms migrate`，合并自定义模板并按需重建静态资源。回滚第七个迁移会删除本批新增字段和记录。

- 登录后台进入 `/admin/catalog` 管理多级分类、品牌和参数模板。产品编辑页按展示顺序填写媒体编号，第一张为主图。删除媒体会解除相册关联。模板每行一个参数名，产品用 `名称=值` 填写。`/products` 支持 q、category（包含下级）、brand、parameter 和 value 筛选。
- 后台 `/admin/products?translation=missing` 集中展示缺少英文名称的产品，可直接跳到译文字段。产品英文名称非空会启用 `/en/products/{id}`，附带双向 hreflang 和 canonical。产品站点地图只列已发布内容。`/en/products` 和 `/en/inquiry` 提供英文产品及询价入口。规格、单位、技术参数由两种语言共用。配置 APP_URL 和带国家码的纯数字 TRADE_WHATSAPP 可启用产品页 WhatsApp 链接。
- 产品页记录会话首次非空 utm_source 和 utm_campaign。管理员通过 `/admin/customers` 查看按邮箱汇总的客户、编辑备注并查看渠道询盘和成交数。垃圾询盘不参与统计。`POST /admin/inquiries/{id}/follow` 记录负责人和说明，到期时间按服务器本地时间填写，负责人可选启用的管理员和业务员。用 `wmcms user:create --email sales@example.org --role sales` 创建业务员。业务员只可查看和跟进本人获分配的询盘，更新状态，管理本人的资料、会话和通知。转交、补发邮件、客户档案及统计仅限管理员。
- 调度进程按 TRADE_BASKET_HOURS（默认 24）清理闲置篮子，恢复占用超过五分钟的邮件任务并提醒到期跟进。邮件可能重复送达。
- `wmcms db:backup` 在 BACKUP_DIR（默认 storage/backups）生成并校验 SQLite 快照。BACKUP_DAILY=true 启用每日自动备份，BACKUP_DAYS 默认保留 30 天，手动快照不自动清理。目录需支持硬链接并限制访问。备份仅含数据库，配置和媒体需另行保存。
- `wmcms db:restore --from storage/backups/daily-2026-12-22.sqlite --to storage/restored.sqlite` 只允许写入新路径。确认恢复内容后停服，调整 DATABASE_PATH 并按需迁移后重启。恢复旧快照时先检查待投递任务。

## 路由概览

**公开站点**

- `GET /`、`/articles`（`?sort=newest|oldest|popular&page=`）、`/search?q=`
- `GET /category/{slug}`、`/tag/{slug}`、`/article/{slug}`、`/page/{slug}`
- `GET /feed.xml`、`/sitemap.xml`、`/robots.txt`
- `GET /media/{filename}`（仅允许数据库登记的 32 位十六进制文件名，`Cache-Control: public, max-age=604800`）
- `GET /ws?topic=public`（WebSocket 实时订阅公开事件，无需登录）
- 未知路径返回站点风格 404。

**JSON API（只读）**

- `GET /api/v1/stream`：SSE 实时流，仅支持公开频道 `public`（其他 `topic` 返回 403）。
- `GET /api/v1/health`：数据库可用时 `200` `{"data":{"status":"ok","service":"wmcms","version":"1.1.0","database":"ok","time":...}}`；不可用时 `503` `degraded`。
- `GET /api/v1/articles`：`page`（≥1）、`per_page`（1–50，默认 10）、`sort=newest|oldest|popular`、`q`（≤100 字符）、`category`、`tag`；响应含 `data` 与 `meta{page,per_page,total,total_pages,sort}`，文章内嵌标签。
- `GET /api/v1/articles/{slug}`、`/categories`、`/tags`、`/pages/{slug}`、`/settings`（仅公开设置键）。
- 草稿、定时未到期内容在 API 中不可见；`/api` 前缀下的 404/405 返回 JSON。

**后台（`/admin`）**

- 页面：登录（支持「记住我」）、仪表盘、文章 / 分类 / 页面 CRUD、文章回收站（恢复 / 彻底删除）、媒体库上传与删除、站点设置、个人资料与修改密码、通知中心、登录会话管理（强制下线其他设备）、操作审计（仅管理员）。
- 所有写操作先经 CSRF 中间件；`RequireAuth` 保护后台登录态（未登录页面请求 302 到 `/admin/login?next=...`，`Accept: application/json` 或 `/api` 返回 401 JSON），并校验会话跟踪记录（已撤销/强制下线/空闲超时会立即失效）；客户档案、站点设置与审计额外要求 `RequireAdmin`。
- 实时通道：`GET /admin/ws?topic=admin`（仅管理员）与 `GET /admin/ws?topic=user:<本人ID>`；公开 `/ws` 登录后也可订阅 `user:<本人ID>`。主题鉴权失败返回 401/403，WebSocket 服务端先推 `connected` 再转发事件并定期 Ping；后台 `admin.js` 自动重连订阅 `admin` 主题。
- 表单校验失败返回 `422` 并保留输入与字段错误；成功使用 `303` + 一次性 Flash；登录后仅允许站内 `next` 跳转。
- 文章状态：`draft`、`published`、`scheduled`；`published` 的发布时间默认当前时间，改为立即发布时不会保留未来的定时时间；标签支持 `,`、`，`、`、`、换行分隔；空摘要自动从正文提取；slug 冲突自动追加 `-2`、`-3`…，纯中文标题回退为 `article-<8 位哈希>`。
- 独立页面：已发布且勾选「显示在导航」时出现在前台主导航。
- 文章删除为软删除（记录 `articles.deleted_at`）：移入回收站后前台与 API 不可见，可恢复；彻底删除会移除文章及标签关联并写入审计。

## 认证与安全

- 密码哈希：PBKDF2-HMAC-SHA256，120,000 次迭代，随机 16 字节盐，格式 `pbkdf2-sha256$<iter>$<salt>$<key>`；未知邮箱同样执行一次哈希以防计时枚举。
- 会话：文件存储，HMAC 签名 Cookie；登录时清空旧会话数据并轮换 CSRF 令牌。每次登录在 `admin_sessions` 写入跟踪记录，后续请求校验其撤销状态与空闲超时并刷新最后活动时间。
- 记住我：登录勾选 `remember` 后签发 `wmcms_remember`（`selector:validator`，服务端只存 validator 哈希）；会话 Cookie 丢失后，安全方法请求可凭其自动登录并轮换新令牌，旧令牌一次性失效；登出、强制下线、修改密码或用户被禁用会撤销对应令牌/会话。
- 操作审计：登录/登出/记住我自动登录、文章与回收站、分类、页面、媒体、设置、资料改密、用户与通知/会话管理等写操作写入 `audit_logs`，后台管理员可按动作与关键词筛选分页查看。
- 站内通知：`services.Notifications` 写入 `notifications` 并触发 `notification.created` 事件，后台显示未读角标、支持按未读筛选、单条/全部标为已读与删除（仅本人通知）。
- CSRF：会话内 64 位十六进制令牌，表单隐藏字段 `csrf_token` 或请求头 `X-CSRF-Token` 均可。
- 全局安全响应头：`X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`、`Referrer-Policy: strict-origin-when-cross-origin`。
- 媒体上传：按内容嗅探仅接受 JPG/PNG/GIF/WebP，随机文件名，限制大小（默认 5 MB）。
- 后台页面带 `noindex,nofollow`；`robots.txt` 禁止抓取 `/admin` 与 `/api/`。

## 缓存与实时能力

- 缓存：`cache.Manager` 支持 `memory`（单进程）、`file`（目录原子写，多进程共享）、`database`（SQLite `cache` 表，依赖迁移），统一 JSON 序列化、键前缀与 TTL；支持 `Remember[T]`、`Increment`、`Forget`、`Flush`、`Count`，站点设置读取缓存 `settings:all` 并在写入后失效。
- 实时：`realtime.Hub` 为进程内主题 Pub/Sub（`public`、`admin`、`user:<id>`），监听器将文章/用户/设置/通知等事件广播到对应主题；`/ws`、`/admin/ws` 走 WebSocket，`/api/v1/stream` 走 SSE。
- 轻量 ORM：`database/orm` 提供泛型 `Repository[T]` 与 `Query`（条件、排序、分页、计数、软删除、字段映射与钩子），业务服务统一经 ORM 访问表结构，未引入第三方 ORM 依赖。
- 参数校验：`validation` 包提供 Laravel 风格规则与中文默认消息，支持全局 `Extend`、局部 `WithRule`、`Labels`/`Messages`、`nullable`/`sometimes` 与 `Validated`；`Form`/`NewRequest` 提供带授权（`ErrUnauthorized`）的表单请求抽象。业务服务的 `services.ValidationErrors` 是 `validation.Errors` 的类型别名，密码/文章/分类/页面/设置校验统一改用 `validation.Make` 并保持既有中文错误文案。
- 前端资源：`assets` 包按 `config/frontend.yaml` 加载兼容 Vite 的 `manifest.json`（缺失时回退 `/static/<资源名>`），支持 `Styles`/`Scripts` 依赖与去重、`DevServer` 覆盖；`assets:build` 无 Node 依赖地为 `resources/public/static` 生成内容哈希副本与清单并清理失效旧文件。
- Inertia 协议：`inertia` 包处理 `X-Inertia`/`X-Inertia-Version`（GET 版本冲突返回 `409` + `X-Inertia-Location`）、`X-Inertia-Partial-Component/Data/Except` 部分刷新；`handlers/render` 对普通浏览器注入 `#app` 的 `data-page` 并设置 `Vary: X-Inertia`，对 Inertia 请求返回页面 JSON（带 `X-Inertia: true`，组件名默认 `public/<page>`、`admin/<page>`、`auth/<page>`，可用 `InertiaComponent` 覆盖）。默认模板通过 `.Styles`/`.Scripts` 输出资源链接。
- CLI 生成器：`make:*` 可生成模型、服务、命令、队列任务、事件监听器、迁移、端到端测试、处理器与中间件骨架，生成 Go 代码自动 `go/format`。

## 队列与定时发布

- 队列由 SQLite `jobs` 表驱动，支持队列名、延迟执行（`available_at`）、最大尝试次数与指数退避（第 n 次失败后等待 `retry_delay_seconds * 2^(n-1)` 秒，封顶 `max_backoff_seconds` 默认 3600）、panic 捕获、失败记录保留与清理；失败任务可通过 `queue:failed` / `queue:retry` / `queue:forget` / `queue:flush` 管理。
- `article.publish` 任务把到期的定时文章改为 `published`（保留原定发布时间并触发 `events.ArticlePublished`）。
- `schedule` 内核还执行询价篮和邮件维护、到期跟进提醒及可选每日备份，原有任务包括：
  - `publish-scheduled`：扫描 `status=scheduled` 且 `published_at <= now` 的文章，派发 `article.publish` 任务；
  - `prune-failed-jobs`：清理超过 `queue.prune_after_days` 天的失败任务。
- `config/process.yaml` 默认启用 `queue` 与 `schedule` 两个自定义进程，由 `wmcms start` 一并拉起；也可手动运行 `schedule:run` / `queue:work --once`。

## 配置说明

- 配置值支持 `${ENV:default}` 占位符，由 webmango 配置加载器解析。
- `config/cache.yaml`：`driver`（`memory`/`file`/`database`）、`path`、`table`、`prefix`、`default_ttl_seconds`。
- `config/session.yaml`：文件会话有效期、Cookie 参数及「记住我」`remember_days`/`remember_cookie`。
- `config/queue.yaml`：队列名、最大尝试次数、退避基数 `retry_delay_seconds`、封顶 `max_backoff_seconds`、轮询间隔与失败任务保留天数。
- `config/middleware.yaml` 全局中间件顺序：`security_headers`、`static`、`cors`、`access_log`、`body_limit`。
- `config/view.yaml` 的视图目录为 `resources/views`；模板采用「header + page + footer」三段分别渲染后拼接，模板函数仅提供 `json/upper/lower/title/join/date/safeHTML`。
- `config/frontend.yaml`：`source_dir`、`output_dir`、`manifest`、`base_url`、`fallback_url`、`dev_server`、`version` 与 `inertia.enabled`/`inertia.root_id`；渲染器通过 `render.New(..., render.WithAssets(...), render.WithFrontendVersion(...), render.WithInertia(...), render.WithInertiaRootID(...))` 接入，资源版本为空时按清单哈希 → `dev` 回退。
- `resources.Ensure` 会把内嵌的默认模板与静态资源补全到 `resources/views` 与 `resources/public/static`（已存在的文件不覆盖，便于定制主题）。
- 上传与数据库默认位于 `storage/`，文件缓存默认位于 `runtime/cache`，可在配置或环境变量中覆盖。

## 测试

```bash
go test ./... -count=1
go vet ./...
gofmt -l .
```

测试覆盖：

- `bootstrap`：`.env` 解析与不覆盖既有变量、`BasePath`；
- `models`：slug 生成/哈希回退、状态与角色辅助方法；
- `database`：迁移/幂等/状态/回滚、示例种子幂等、轻量 ORM 仓库与字符串主键等；
- `cache` / `validation` / `assets` / `inertia` / `realtime`：三种缓存驱动、校验规则与消息、`Errors`/`Form` 抽象与自定义规则、资源清单/回退/构建清理、Inertia 协商/部分刷新/注入与 Hub 发布订阅与主题逻辑；
- `services`：密码哈希与校验、用户生命周期、队列成功/指数退避/失败/panic/清理与失败任务管理、文章软删除、会话跟踪与空闲超时、记住我令牌轮换/撤销/清理、审计筛选分页与清理、通知已读与越权、媒体清理，以及校验迁移后的文案与数值边界（如 `posts_per_page`）；
- `commands`：命令注册与帮助、参数解析、随机密码、安装/迁移/种子/用户/队列/缓存/会话/媒体/前端构建命令、各 `make:*` 生成器输出与 `--force`/非法名称处理；
- 根包：CLI 分发（help、worker 模式、框架命令委托、应用命令拦截与绝对路径 base）；
- `tests/feature`：以临时目录隔离数据库/运行时/会话/缓存/上传，使用 `httptest.NewRecorder` 直接驱动 `app.ServeHTTP`，覆盖公开站点、Feed/Sitemap/Robots/静态资源、API、登录/CSRF/权限/退出、记住我自动登录与令牌轮换、会话列表与强制下线、分类/文章/页面/设置 CRUD、回收站恢复与彻底删除、操作审计、通知中心、媒体上传与访问、修改密码、定时发布、SSE 与真实 WebSocket 升级广播、Inertia JSON/版本冲突/部分刷新与清单资源 URL。

> feature 测试与命令测试会调用 `webman.BuildApp`（替换进程级全局配置/容器/日志），因此不要在这些包中使用 `t.Parallel()`。

## 设计对照

| laravel/go 习惯 | wmcms（webmango 扩展） |
| --- | --- |
| `bootstrap/app.php` | `bootstrap/app.go`：`Options/OptionsAt` 返回 `webman.Options`，`Setup` 装配服务与处理器 |
| `artisan` 命令 | `commands` 包自注册命令 + 根包 `Dispatch` 拦截；其余交给 webmango CLI |
| `routes/web.php`、`api.php` | `routes/web.go`、`api.go`、`admin.go`，入口 `routes.Register` |
| Controller / Service / Model | `handlers/*` + `services` + `models`（`database/orm` 泛型轻量 ORM） |
| Migration / Seeder | `database/migrations`、`database/seeders`，由 `migrate*` 与 `db:seed` 驱动 |
| Queue Job / Scheduler | `jobs`、`services.Queue`（SQLite 队列 + 失败管理）、`schedule.Kernel` + `processes` 自定义进程 |
| Events / Listeners / Broadcast | `events`、`listeners`、`realtime`（事件广播到 WS/SSE 主题） |
| Cache / Validation / Frontend 扩展 | `cache`（三驱动）、`validation`（规则 + FormRequest）、`assets`（清单/构建）、`inertia`（协议适配）、`services.Remember`/`Sessions`/`Audit`/`Notifications` |
| Artisan 生成器 | `make:*` 命令生成模型/服务/命令/任务/监听器/迁移/测试/处理器/中间件 |
| Blade 模板 | `resources/views` + webmango 模板引擎（三段拼接布局） |
| Feature Tests | `tests/feature`（进程内 HTTP 测试 + 真实 WS 升级测试，无需外部服务） |

## 已知限制

- API 目前只读；产品及询盘写入通过 HTML 表单完成（未开放 Bearer Token / 写 API）。
- 正文按可信 HTML 原样渲染（适合单管理员/小团队站点），未集成富文本清洗或 Markdown 编辑器。
- 会话存储与队列、调度基于单机文件/SQLite；多机部署需要共享会话与数据库方案。实时 Hub 为进程内广播，多进程需外部广播桥接。
- 中文标题无法直接生成 ASCII slug，会回退为哈希形式；如需可读英文 slug 请在后台手动填写。
- 图片库支持批量上传与按需缩略图，PDF 由资料插件单独管理。
- 全文搜索目前为 `LIKE` 查询，FTS5 暂未启用。

## 外贸扩展与插件（第八、九次迁移）

- 先备份，再在停写窗口执行 wmcms migrate。迁移 20261223_000008 兼容原产品与询盘，回滚会丢弃新增数据。自定义主题请合并本次新旧模板。勿在生产库做回滚演练。
- 管理员通过 /admin/plugins 查看 22 个编译期内置插件的状态与入口。配置文件 config/plugins.yaml 对应 .env.example 的 PLUGIN_* 开关，修改后同步重启 HTTP、队列与调度进程。停用插件保留数据。自动分配与客户回执默认关闭。
- /contact 与 /en/contact 可不选品咨询。询盘和咨询均支持 5 MB 内的单个 PDF、JPEG 或 PNG，附件保存在数据库中，仅在受限的询盘详情下载。/admin/inquiries 支持条件筛选、到期视图与当前数据范围 CSV 导出。PLUGIN_DISPATCH 开启后优先匹配同邮箱最近负责人，否则按在职销售编号轮转。
- 开启 MAIL_ENABLED 后 MAIL_INQUIRY_TO 可用英文逗号分隔，另通知投递时已分配的在职负责人。PLUGIN_RECEIPTS 开启后才发客户回执，文案见 config/mail.yaml，{number} 替换为编号。成功投递按收件人记录，重试跳过已有成功记录。仅用模拟邮件测试。
- /admin/batch 预览或导入最多 500 条 XLSX 或 UTF-8 CSV 基础产品数据，每批 2 MB 内，新增草稿，重复 SKU 整批回滚；支持按编号批量变更发布状态。基础 CSV 不含相册、分类、独立规格及扩展字段，不可用于完整备份。
- 产品编辑器可设置外贸字段、中英文 SEO、英文技术参数、独立规格与短地址。规格行格式为 规格|SKU|起订量|参考价格|交期。旧地址保留并永久跳转，避免将旧地址再次分配给其他产品。
- /admin/documents 管理公开 PDF 及产品关联资料，/downloads 和 /en/downloads 展示。/admin/blocks 按语言、栏目和短地址维护中英文内容，英文首页 /en，新闻 /en/articles，搜索 /en/search，内容路径 /info/{kind}/{slug} 可带 /en 前缀。/admin/analytics 显示累计统计。客户详情 /admin/clients/{询盘编号} 按邮箱展示历史、等级、标签和负责人。/admin/inquiries/{id}/quote 保存文本报价版本。
- 停写后运行 wmcms site:backup --to NEW_DIR，使用 wmcms site:restore --from DIR --to NEW_DIR 恢复到独立新目录，目标父目录须存在。包含 site.sqlite、uploads、config 和 resources，未包含 .env、程序及外部服务。单独保管环境变量与程序版本，限制备份目录访问。成功标记为 COMPLETE。恢复仅暂存文件，使用前按目标站配置数据库和上传路径。原 db:backup 及 BACKUP_DAILY 仍仅处理数据库。

- 产品编辑页可按新 SKU 复制为草稿，复制时清空短地址与独立规格配置。/compare 和 /en/compare 通过重复的 id 参数比较 1 至 4 款已发布产品。询盘列表提供跟进计数，详情提供管理员投递记录。已保存报价可通过 ?version=编号 查看打印版，追加 &pi=1 打印形式发票。可手填或自动合计，使用浏览器另存为 PDF。

- PLUGIN_QUALITY 默认开启，管理员使用 /admin/quality 查看在售产品中英文标题重复、缺少摘要和主图以及逐字段翻译覆盖率。同栏目与短地址的双语已发布内容会自动关联并进入站点地图。

- 启用自动分配时，优先选择已启用客户插件中指定的在职负责人，其次沿用同邮箱最近的有效负责人，再按 TRADE_ASSIGN_RULES 顺序匹配，最后轮转。规则样例 country:Canada=12;sku:ABC=13;category:5=14;language:en=15，等号右侧是已启用的业务员或管理员编号，分类匹配产品直接分类。营销报表 /admin/analytics 支持 start、end 两个 UTC 日期和 export=1。每个询盘维度展示最多 100 项，事件展示最多 200 项。

## 第九次迁移与插件使用

升级到 20261224_000009 后才能启动本版 HTTP、队列与调度。自定义主题需同步 resources/views 和静态资源。运行前先在独立副本上验证备份恢复和迁移。生产回滚请保留完整快照，Down 会删除本次新增的业务记录。

- 产品版本和回收站位于产品管理。变更前自动存档。恢复始终为草稿，已删除的媒体或分类需要先处理。独立规格支持追加第六列相册图片编号。批量管理支持单表 XLSX 预览，列顺序同 CSV。报价勾选自动计算时每行输入 品名|数量|单价，数量和单价最多四位小数，金额逐行四舍五入到两位再相加。
- 管理员在 /admin/assign 批量转交询盘。CRM 通过邮箱建立联系人关系，合并后使用主档负责人，原单据及原始归属保留，解除关联按邮箱逐一操作。启用 PLUGIN_RECEIPTS 后可在 /admin/receipts 覆盖回执正文。
- PLUGIN_FORMS 开启时可设置 TRADE_FIELDS=budget|预算|Budget|required，多项用英文分号分隔，最多 12 个文本字段。PLUGIN_ANTISPAM 开启时 TRADE_SPAM_TERMS 以英文分号分隔，命中关键词或五个以上链接即标为垃圾，跳过初次分单和邮件。部署后定期复核误判。
- PLUGIN_SEARCH 支持 TRADE_SYNONYMS=motor,engine,电机 和纯数值技术参数区间，范围使用同一单位。无筛选时提供最多 200 个产品名联想。PLUGIN_IMAGES 支持一次最多 20 张图片，遇错保留已上传部分。媒体链接可带 ?w=320、640、1200 和 crop=1，按需缩放或居中裁剪，无法转换时返回原图。
- PLUGIN_QUALITY 在 /admin/quality 记录产品英文审核，产品变更后提示复核，不强制拦截发布。PLUGIN_CONTENT 在 /admin/blocks 维护多语内容，正文用单独的 --- 行分段。可通过 ?source=article&id=编号 或 ?source=page&id=编号 复制原文后翻译。相同语言、栏目和短地址保存将覆盖原页面。其他语言链接 /intl/ar/info/faq/trade，ar、fa、he、ur 正文支持 RTL。/admin/history/{article|page|block}/{编号} 可恢复标题与正文为草稿。
- PLUGIN_TRACKING 默认关闭。配置 GA4_ID 或 GOOGLE_ADS_CONVERSION（AW-数字/标签），或优先使用 GTM_ID。前台访客选择同意后才加载标签，可以通过隐私选项撤回。事件为 view_item、add_to_cart、generate_lead。该开关只控制外部标签，站内统计由 PLUGIN_ANALYTICS 控制。上线前核对隐私文案、容器及事件去重。
- PLUGIN_OPERATIONS 默认开启。/admin/health 展示 SQLite 查询结果、失败和延迟任务，调度对异常发送站内告警。PLUGIN_SITEBACKUP 默认关闭。启用后每天写 SITE_BACKUP_DIR，默认使用 BACKUP_DIR，可另设 SITE_BACKUP_MIRROR 指向已挂载的独立存储。两个目录必须分开且位于备份源以外。站点目录按日期保留，不自动清理，需规划容量。数据库与文件并非同一瞬间的快照，建议低峰停写。失败目录会保留以供核对，未完成时告警。

## 可选登录与外部接口

- PLUGIN_FACTOR 默认关闭。部署前为每个后台用户单独生成随机 Base32 密钥，按用户编号与验证器配对。TOTP_ACCOUNTS 格式为 编号=密钥，多用户以英文分号分隔，仅通过受控环境注入。先在独立环境验证登录，再全站启用。使用 30 秒六位动态码，服务器和设备需同步时间。未配置的账号无法登录。开启时后台禁用记住我。人员变化需同步维护密钥。密钥不写入项目或数据库，另行保管。
- PLUGIN_ASSISTANT 启用后管理员在 /admin/draft 主动发送选定文字。TRADE_AI_URL 为兼容 Chat Completions 的完整 HTTPS 地址，TRADE_AI_MODEL 指定模型，TRADE_AI_KEY 通过环境变量设置。结果只供人工校对。
- PLUGIN_TRANSFER 启用后从询盘详情进入 /admin/transfer/{编号}。管理员确认后向 TRADE_ERP_URL 发送 JSON，可使用 TRADE_ERP_KEY 作为 Bearer 令牌。接收端以 inquiry_id 去重，其他字段为 status、items、country、created_at。TRADE_WECHAT_WEBHOOK 为企业微信群机器人 HTTPS 地址，消息仅提示编号。外部集成默认禁用，不会自动发送。

## 第十次迁移和扩展管理

升级前保留数据库和文件副本，在停写窗口运行 wmcms migrate 到 20261225_000010，再重启进程。同步模板和静态文件，已存在的模板不会被自动覆盖。新增扩展默认开启，停用保留数据。

| 入口 | 使用方式 |
|---|---|
| /admin/access | 管理员按编辑和销售两类建立自定义角色。按同类型同名更新，未分配时保持系统权限。业务员数据仍限本人。未勾写入时只读。|
| /admin/plugins | 支持即时开关的模块提供启用、停用和恢复部署默认值。公告插件可粘贴 JSON 安装及升级。仅接受名称、整数版本、文本、站内链接，不执行外部代码。认证、队列等启动项修改配置后重启进程。|
| /admin/locales | PLUGIN_LOCALES 控制 HTML 页面词典。按完整可见文字翻译，语言代码例如 fr、ar、pt-br。访客通过 ?locale=fr 选择，?locale=default 恢复。翻译未配置时使用原文。保留表单值和脚本，不改 Inertia 数据、邮件或后台。|
| /admin/studio | PLUGIN_STUDIO 维护单一主站，页面使用 /s/主站短地址/页面短地址。|
| /admin/videos | PLUGIN_VIDEOS 管理 MP4 草稿、发布和下架。安装含 libx264 和 AAC 的 FFmpeg 并设置 VIDEO_FFMPEG 为可执行文件路径。转码超时 90 秒，单文件最大 64 MiB。HTTP_BODY_LIMIT 默认 65 MiB，反向代理也需要允许相应大小。视频保存在 uploads/videos，使用站点快照备份。|
| /admin/erp | PLUGIN_TRANSFER 默认关闭。启用后使用 TRADE_ERP_SYNC_URL 和 TRADE_ERP_KEY 向 HTTPS 接口提交 JSON。人工操作拉取和推送。同步接口独立于原询盘接口。|

ERP 拉取请求为 {"action":"pull"}，返回数据示例如下，可直接填入本地录入框。推送发送 {"action":"push","data":同结构对象}。推送包含在售主 SKU 及本地订单，未同步库存以 Updated 为零表示。接收端应忽略未同步的库存值。数量按整数保存，价格为十进制字符串，Updated 为 Unix 秒。每个订单号对应一个 SKU，状态支持 open、paid、shipped、closed、cancelled。只接受较新时间戳，整批失败回滚，产品价格变更写入版本。上线前按实际 ERP 协议联调。

```json
{"Inventory":[{"SKU":"ABC","Stock":20,"Price":"1.25","Currency":"USD","Updated":1799000000}],"Orders":[{"Number":"PO01","SKU":"ABC","Quantity":2,"Status":"paid","Updated":1799000000}]}
```

### 本地验收

运行 go test ./... -count=1 和 go vet ./...。tests/feature/commerce_test.go 使用临时数据库、本地 TLS 模拟 ERP。视频测试需要 PATH 中的 ffmpeg。可选浏览器测试使用 Node、playwright-core 和 Chrome。将 WMCMS_BROWSER_TEST 指向 tests/feature/commerce-browser.js 的绝对路径，WMCMS_CHROMIUM 指向 Chrome，NODE_PATH 指向安装 playwright-core 的 node_modules。运行 go test ./tests/feature -run TestCommerce -v -count=1。浏览器只连接本机隔离站点。

真实部署验收还包括生产规模副本的备份与恢复、代理上传限制、域名与 TLS、专用测试邮箱、标签平台调试、供应商 ERP 沙箱、手机真机和目标国家网络。不要向真实客户投递测试数据。

## 第十一次迁移 · 单租户与国际化

升级前请备份原库和上传文件。停写后运行 `wmcms migrate` 并重启各进程。旧库优先选已发布站点中编号最小的作为主站，没有已发布站点时选最小编号。其他站点和页面原样留在库中，后台和前台均无法访问。首次保存后主站短地址固定。回滚本次迁移会移除单站限制、语言 SEO 记录及新增邮件模板。

- 设置 APP_URL 为正式 HTTPS 根地址。启用 PLUGIN_LOCALES，在 /admin/locales 维护正文词典，在 /admin/seo 配置页面路径、语言、标题、描述及关键词。已有多语版本时以中文路径作为主路径，例如 /products/motor。发布后可以访问 /products/motor?locale=fr-ca。已有原生英文地址优先，未发布页面不会加入站点地图。修改短地址时请同步更新 SEO 路径。词典语言没有页面 SEO 时仅供浏览，不索引该语言副本。
- /admin/mail-copies 分别配置团队通知及买家回执的主题和正文。按询盘语言匹配区域代码及基础语言，正文必须含 {number}。没有自定义模板时，中文及无语言的回执使用原中文模板，其他语言使用原英文模板，团队保留中文默认文案。邮件需要 MAIL_ENABLED 和队列，买家回执还需 PLUGIN_RECEIPTS。仅用模拟收件人验证。
