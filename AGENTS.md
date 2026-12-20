# AGENTS.md

面向在本仓库工作的 AI/人类协作者的说明。

## 项目定位

- `wmcms` 是独立 Go 模块（`github.com/momochong0/wmcms`），以 `github.com/momochong0/webmango/go` v0.2.0 为框架，作为其上的扩展应用。
- 框架仓库位于 `../wmcms`（GitHub `momochong0/webmango`），除非任务明确要求，不要修改框架仓库；需要框架能力时优先在 wmcms 内组合或向框架最小化提议。
- 数据层为纯 Go SQLite（`modernc.org/sqlite`），无 CGO、无 ORM。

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
- **命令**：在 `commands/` 各文件 `init()` 中 `Register`。`Dispatch` 先处理 worker 模式与 help，再匹配已注册命令；其余委托 `webman.Main`。命令输出统一走 `commands.Output` / `commands.ErrorOutput`（测试可重定向），不要直接 `fmt.Println`。
- **装配**：`bootstrap.Setup` 只装配依赖，不执行迁移。`bootstrap.OptionsAt(base)` 不读 `.env`，测试用它 + `t.Setenv` 隔离目录；生产入口 `bootstrap.Options()` 会先加载 `.env`（不覆盖已有环境变量）。
- **配置**：新增配置写在 `config/*.yaml`，读取统一用 `app.Config()`，敏感/可覆盖项使用 `${ENV:default}`。不要在代码中硬编码路径。
- **路由**：`routes/web.go`、`api.go`、`admin.go` 声明，`routes.Register` 从容器解析处理器。新增受保护后台路由放入 `admin` 受保护子组；管理员专属再叠加 `RequireAdmin`。
- **处理器**：HTTP 处理器只做参数解析、调用服务、渲染或重定向；业务校验与数据访问放在 `services/`。后台表单校验失败返回 422 并保留输入，成功用 303 + `middleware.Flash`；写操作不要绕过 CSRF 中间件。
- **模板**：`handlers/render` 将 `partials/header + page + partials/footer` 分段渲染后拼接。模板函数仅有 `json/upper/lower/title/join/date/safeHTML`；`*time.Time` 用模型上的 `.PublishedTime` / `.LastLoginTime` 辅助方法；map 缺失键会输出 `<no value>`，用 `{{ if }}` 或 `index` 处理。默认模板内嵌于 `resources/`，`resources.Ensure` 只补缺失文件、不覆盖已有文件。
- **服务与错误**：字段校验返回 `services.ValidationErrors`；不存在返回 `services.ErrNotFound` 等哨兵错误，处理器用 `errors.Is` 映射 HTTP 状态。新增服务时在 `bootstrap.Setup` 中通过 `webman.Set` 注册并用 `webman.Resolve` 解析（需要类型化访问时）。
- **队列与调度**：任务名/负载结构体与处理器放在 `jobs/`，通过 `jobs.RegisterAll` 注册；定时任务定义在 `schedule/schedule.go`。`processes/` 中进程通过配置 `config/process.yaml` 启停。
- **数据库变更**：新增迁移追加到 `database/migrations/migrations.go`（含 `Up` 与 `Down`，保证可回滚），不要修改已发布迁移的语义；种子数据保持幂等。

## 测试约定

- 单元/服务测试放在对应包内（`bootstrap`、`models`、`database`、`services`、`commands`、根包）。
- HTTP 端到端测试放在 `tests/feature`，复用 `tests/feature/harness_test.go` 的 `newTestEnv` 与 `testClient`（`httptest.NewRecorder` 直接调 `app.ServeHTTP`）。每个测试使用 `t.TempDir()` 隔离 `DATABASE_PATH/RUNTIME_PATH/LOG_DIR/SESSION_PATH/UPLOADS_DIR`。
- `webman.BuildApp` 会替换进程级全局配置/容器/日志，因此涉及它的测试**不要并行**（不要 `t.Parallel()`）。
- 需要断言 CLI 分发时替换根包 `delegateMain`，不要触发真实 `webman.Main`（它会 `os.Exit`）。
- 修改行为时同步更新/新增测试；提交前确保 `go test ./... -count=1`、`go vet ./...`、`gofmt -l .` 干净。

## 提交与产物

- 不提交构建产物与运行数据：`*.exe`、`storage/`、`runtime/`、`.env`、日志、SQLite 文件（见 `.gitignore`）。`.env.example` 需要维护。
- 代码注释与用户可见文案使用中文；文件保持 UTF-8 无 BOM；换行 LF（见 `.gitattributes`）。
- 文档（README/AGENTS/.env.example）随命令、配置、路由或环境变量的变化同步更新。
