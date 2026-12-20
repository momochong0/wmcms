// Package seeders 提供 wmcms 的示例数据写入器（幂等：按 slug 跳过已存在记录）。
package seeders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/momochong0/wmcms/models"
)

// Summary 汇总一次示例数据写入的结果（仅统计本次新建的记录）。
type Summary struct {
	Categories      int
	Tags            int
	Articles        int
	Pages           int
	SkippedArticles int
}

type categoryDef struct {
	Name, Slug, Description string
	SortOrder               int
}

type tagDef struct {
	Name, Slug string
}

type articleDef struct {
	Slug        string
	Title       string
	Excerpt     string
	Body        string
	Category    string // 分类 slug
	Tags        []string
	Status      string
	PublishedAt *time.Time
	CreatedAt   time.Time
	Views       int64
}

type pageDef struct {
	Slug, Title, Body, Status string
	ShowInNav                 bool
	SortOrder                 int
}

// Demo 写入一套完整的中文示例内容：4 个分类、6 个标签、7 篇文章（5 篇已发布、
// 1 篇草稿、1 篇定时发布）与 3 个页面。已存在的记录按 slug 跳过，可重复执行。
func Demo(ctx context.Context, db *sql.DB) (Summary, error) {
	var sum Summary
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return sum, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now()
	nowUnix := now.Unix()

	categories := []categoryDef{
		{"工程实践", "engineering", "真实项目中的 Go 工程化、数据存储与部署经验。", 1},
		{"框架笔记", "framework", "webmango 框架的设计、用法与扩展技巧。", 2},
		{"内容运营", "content", "内容规划、发布节奏与站点运营。", 3},
		{"产品设计", "design", "内容产品的信息架构与交互设计。", 4},
	}
	catIDs := map[string]int64{}
	for _, c := range categories {
		id, created, err := ensureCategory(ctx, tx, c, nowUnix)
		if err != nil {
			return sum, err
		}
		catIDs[c.Slug] = id
		if created {
			sum.Categories++
		}
	}

	tags := []tagDef{
		{"Go", "go"},
		{"webmango", "webmango"},
		{"wmcms", "wmcms"},
		{"SQLite", "sqlite"},
		{"架构", "architecture"},
		{"教程", "tutorial"},
	}
	tagIDs := map[string]int64{}
	for _, t := range tags {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE slug = ?`, t.Slug).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			res, ierr := tx.ExecContext(ctx, `INSERT INTO tags(name, slug, created_at) VALUES(?,?,?)`, t.Name, t.Slug, nowUnix)
			if ierr != nil {
				return sum, ierr
			}
			id, ierr = res.LastInsertId()
			if ierr != nil {
				return sum, ierr
			}
			sum.Tags++
		} else if err != nil {
			return sum, err
		}
		tagIDs[t.Slug] = id
	}

	articles := demoArticles(now)
	for _, a := range articles {
		var existing int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM articles WHERE slug = ?`, a.Slug).Scan(&existing)
		if err == nil {
			sum.SkippedArticles++
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return sum, err
		}
		catID, ok := catIDs[a.Category]
		if !ok {
			return sum, fmt.Errorf("seeder: 未知分类 %q", a.Category)
		}
		created := a.CreatedAt.Unix()
		var published any
		if a.PublishedAt != nil {
			published = a.PublishedAt.Unix()
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO articles(title, slug, excerpt, body, cover_image, status, category_id, author_id, views, published_at, created_at, updated_at)
			 VALUES(?,?,?,?,'',?,?,NULL,?,?,?,?)`,
			a.Title, a.Slug, a.Excerpt, a.Body, a.Status, catID, a.Views, published, created, created)
		if err != nil {
			return sum, err
		}
		articleID, err := res.LastInsertId()
		if err != nil {
			return sum, err
		}
		for _, ts := range a.Tags {
			tid, ok := tagIDs[ts]
			if !ok {
				return sum, fmt.Errorf("seeder: 未知标签 %q", ts)
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO article_tags(article_id, tag_id) VALUES(?,?)`, articleID, tid); err != nil {
				return sum, err
			}
		}
		sum.Articles++
	}

	for _, p := range demoPages() {
		var existing int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM pages WHERE slug = ?`, p.Slug).Scan(&existing)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return sum, err
		}
		nav := 0
		if p.ShowInNav {
			nav = 1
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO pages(title, slug, body, status, show_in_nav, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?)`,
			p.Title, p.Slug, p.Body, p.Status, nav, p.SortOrder, nowUnix, nowUnix); err != nil {
			return sum, err
		}
		sum.Pages++
	}

	if err := tx.Commit(); err != nil {
		return sum, err
	}
	return sum, nil
}

func ensureCategory(ctx context.Context, tx *sql.Tx, c categoryDef, nowUnix int64) (int64, bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM categories WHERE slug = ?`, c.Slug).Scan(&id)
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO categories(name, slug, description, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?)`,
		c.Name, c.Slug, c.Description, c.SortOrder, nowUnix, nowUnix)
	if err != nil {
		return 0, false, err
	}
	id, err = res.LastInsertId()
	return id, true, err
}

func demoPages() []pageDef {
	return []pageDef{
		{
			Slug: "about", Title: "关于本站", Status: models.PageStatusPublished, ShowInNav: true, SortOrder: 1,
			Body: `<p>本站是 <strong>wmcms</strong> 的示例站点。wmcms 以 <a href="https://github.com/momochong0/webmango">webmango</a> 为框架基础，补齐了内容管理站点的常用能力。</p>
<h2>我们关注什么</h2>
<ul>
<li>用 Go 写清晰、可维护的常驻内存 Web 应用；</li>
<li>把数据库迁移、队列、定时任务与事件机制组织成容易理解的工程结构；</li>
<li>在保持框架轻量的前提下，提供完整的内容管理后台与 JSON API。</li>
</ul>
<p>你可以在后台的「设置」里修改站点标题、描述与页脚文案，本页正文也可以在「页面」中随时编辑。</p>`,
		},
		{
			Slug: "contribute", Title: "投稿指南", Status: models.PageStatusPublished, ShowInNav: true, SortOrder: 2,
			Body: `<p>欢迎分享你使用 webmango 或 wmcms 的实践经验。投稿前请留意以下约定：</p>
<h2>内容要求</h2>
<ul>
<li>主题与 Go Web 开发、内容管理系统或 webmango 生态相关；</li>
<li>示例代码可以直接运行，并注明依赖版本；</li>
<li>标题简洁明确，摘要控制在 160 字以内。</li>
</ul>
<h2>发布流程</h2>
<p>管理员在后台创建文章后，可以先保存为草稿或设置为未来的「定时发布」。到点后，调度进程会派发发布任务，由队列进程完成上线并触发 <code>article.published</code> 事件。</p>`,
		},
		{
			Slug: "privacy", Title: "隐私说明", Status: models.PageStatusDraft, ShowInNav: false, SortOrder: 3,
			Body: `<p>这是一篇草稿页面，不会出现在前台导航中。发布后可用于说明 Cookie 与访问日志的使用方式。</p>`,
		},
	}
}

func demoArticles(now time.Time) []articleDef {
	// 已发布文章的发布时间：按天数依次往前推。
	pub := func(days int) *time.Time {
		t := now.Add(-time.Duration(days)*24*time.Hour - 2*time.Hour)
		return &t
	}
	created := func(days int) time.Time {
		return now.Add(-time.Duration(days) * 24 * time.Hour)
	}
	scheduledAt := now.Add(24 * time.Hour)

	return []articleDef{
		{
			Slug: "build-content-site-with-webmango", Title: "用 webmango 搭建常驻内存内容站",
			Category: "framework", Tags: []string{"webmango", "go", "wmcms"}, Status: models.StatusPublished,
			PublishedAt: pub(2), CreatedAt: created(3), Views: 128,
			Excerpt: "webmango 采用 webman 风格的主从进程模型：HTTP worker 常驻内存处理请求，自定义进程负责队列与定时任务。本文介绍如何用它搭建一个内容站。",
			Body: `<p><a href="https://github.com/momochong0/webmango">webmango</a> 是一个 webman 风格的 Go 常驻内存 Web 框架：主进程负责拉起与守护 worker，HTTP worker 复用同一个应用实例处理请求，自定义进程则适合运行队列消费者和定时任务。</p>
<h2>为什么适合内容站</h2>
<p>内容站点的大多数请求是读操作：首页列表、文章详情、分类归档与 RSS。视图模板、路由表与数据库连接都可以在 worker 内复用，单次请求的开销因此非常低。</p>
<h2>一个最小的应用</h2>
<pre><code>webman.Main(webman.Options{
    Name:     "wmcms",
    Version:  "1.0.0",
    Setup:    bootstrap.Setup,
    Routes:   routes.Register,
})</code></pre>
<p>wmcms 在这个入口之上增加了应用骨架：<code>bootstrap</code> 负责装配服务，<code>routes</code> 注册路由，<code>handlers</code> 处理请求，<code>services</code> 承载业务逻辑，<code>database</code> 管理迁移与种子数据。</p>
<h2>下一步</h2>
<p>阅读《从 laravel/go 到 wmcms：应用骨架与扩展设计》，了解各目录的职责划分与扩展点。</p>`,
		},
		{
			Slug: "wmcms-architecture-from-laravel-go", Title: "从 laravel/go 到 wmcms：应用骨架与扩展设计",
			Category: "engineering", Tags: []string{"go", "wmcms", "architecture"}, Status: models.StatusPublished,
			PublishedAt: pub(5), CreatedAt: created(6), Views: 96,
			Excerpt: "laravel/go 展示了“框架 + 应用骨架”的组织方式：入口只负责引导，bootstrap 装配服务，handlers、services、models 各司其职。wmcms 沿用这一思路，并补上数据库、队列与调度。",
			Body: `<p>laravel/go 的仓库本身几乎不含业务代码：<code>main.go</code> 调用 <code>laravel.Run(bootstrap.Options())</code>，真正的框架位于独立的 <code>laravel/go-framework</code>。这种拆分让应用骨架可以保持轻薄，同时把通用能力沉淀到框架里。</p>
<h2>wmcms 的分层</h2>
<ul>
<li><code>bootstrap</code>：加载 <code>.env</code>，打开 SQLite，构造服务并注册到 webmango 容器；</li>
<li><code>routes</code>：按站点、API 与后台拆分为三个文件；</li>
<li><code>handlers</code>：只关心 HTTP 输入输出，校验与事务交给 <code>services</code>；</li>
<li><code>services</code>：文章、分类、标签、页面、设置、媒体、认证与队列；</li>
<li><code>database</code>：迁移执行器、迁移定义与示例数据；</li>
<li><code>jobs</code>、<code>schedule</code>、<code>processes</code>：队列任务、定时任务内核与自定义进程。</li>
</ul>
<h2>扩展 webmango 的方式</h2>
<p>wmcms 没有修改 webmango 的运行模型，而是组合使用它公开的扩展点：<code>Options.Setup</code> 做依赖注入，<code>webman.RegisterProcess</code> 注册队列与调度进程，<code>event.Dispatcher</code> 分发领域事件，<code>webman.BuildApp</code> 让 CLI 命令在进程内构建应用。</p>
<h2>约定优于配置</h2>
<p>应用配置集中在 <code>config/*.yaml</code>，敏感项通过 <code>.env</code> 与 <code>${ENV:default}</code> 注入。这样既保留了 webman 风格的分文件配置，也避免了把密钥写进版本库。</p>`,
		},
		{
			Slug: "cms-data-modeling", Title: "CMS 数据建模：文章、分类与标签",
			Category: "engineering", Tags: []string{"sqlite", "architecture", "wmcms"}, Status: models.StatusPublished,
			PublishedAt: pub(9), CreatedAt: created(10), Views: 74,
			Excerpt: "一个够用的 CMS 数据模型通常只需要七张表：用户、分类、标签、文章、文章标签关联、页面与设置。本文解释每张表的职责与关键约束。",
			Body: `<p>数据模型决定了 CMS 能走多远。wmcms 的迁移只包含四组表，却覆盖了内容管理最常用的场景。</p>
<h2>核心表</h2>
<ul>
<li><strong>articles</strong>：标题、slug、摘要、正文、封面图、状态、分类、作者、浏览量、发布时间；</li>
<li><strong>categories</strong>：分类名称、slug、描述与排序值；</li>
<li><strong>tags</strong> 与 <strong>article_tags</strong>：标签及多对多关联，删除文章时关联级联删除；</li>
<li><strong>pages</strong>：独立页面，可控制是否出现在导航栏；</li>
<li><strong>users</strong>：后台账号，只保存 PBKDF2 密码哈希；</li>
<li><strong>settings</strong> 与 <strong>media</strong>：键值设置与图片元数据。</li>
</ul>
<h2>用约束兜底</h2>
<p>slug 上的唯一约束、文章到分类的外键 <code>ON DELETE SET NULL</code>、文章标签的级联删除，让业务代码即使有疏漏也不会留下脏数据。SQLite 连接在打开时显式启用 <code>foreign_keys</code>，这一点很容易被忽略。</p>
<h2>查询与索引</h2>
<pre><code>CREATE INDEX idx_articles_status_published
    ON articles(status, published_at);</code></pre>
<p>前台列表总是按「已发布且发布时间不晚于当前时间」过滤，再按发布时间倒序，因此这个联合索引正好覆盖了最热的查询路径。</p>`,
		},
		{
			Slug: "scheduled-publishing-and-queue", Title: "定时发布与队列：让内容按时上线",
			Category: "framework", Tags: []string{"wmcms", "go", "tutorial"}, Status: models.StatusPublished,
			PublishedAt: pub(14), CreatedAt: created(15), Views: 61,
			Excerpt: "定时发布由调度进程与队列进程协作完成：调度进程扫描到期文章并派发任务，队列进程领取任务后把文章状态改为已发布并触发事件。",
			Body: `<p>编辑常常希望文章在第二天早上自动上线。wmcms 用两个自定义进程完成这件事。</p>
<h2>调度进程</h2>
<p><code>schedule</code> 进程每隔 <code>cms.schedule_interval_seconds</code> 秒执行一次 <code>schedule.Kernel</code>。其中 <code>publish-scheduled</code> 任务会查询状态为 <code>scheduled</code> 且发布时间已到的文章，把它们逐个派发为 <code>article.publish</code> 队列任务。</p>
<h2>队列进程</h2>
<p><code>queue</code> 进程从 SQLite 的 <code>jobs</code> 表领取任务。领取动作由一条 <code>UPDATE ... RETURNING</code> 语句原子完成，因此即使运行多个队列进程也不会重复执行同一任务。</p>
<h2>失败与重试</h2>
<p>处理器返回错误时，任务会按线性退避重新排队；达到最大尝试次数后标记为失败，保留错误信息，并由定时任务按配置天数清理。</p>
<h2>本地验证</h2>
<pre><code>wmcms schedule:run        # 立即扫描一次定时任务
wmcms queue:work --once   # 处理一个到期任务</code></pre>
<p>也可以用 <code>wmcms start</code> 一次拉起 HTTP、队列与调度三类 worker。</p>`,
		},
		{
			Slug: "sqlite-for-small-cms", Title: "SQLite 在中小型内容站中的实践",
			Category: "engineering", Tags: []string{"sqlite", "go"}, Status: models.StatusPublished,
			PublishedAt: pub(21), CreatedAt: created(22), Views: 42,
			Excerpt: "对日访问量中等的独立内容站来说，SQLite 往往已经足够：单文件、零运维，配合 WAL 与忙等待也能支持多个进程同时读写。",
			Body: `<p>选择 SQLite 的理由很简单：备份就是复制一个文件，不需要额外部署数据库服务，本地开发与测试也没有环境差异。对独立博客、文档站与小团队的内容站点来说，它通常已经足够。</p>
<h2>让并发更从容</h2>
<ul>
<li>开启 <code>journal_mode=WAL</code>，读写可以并行；</li>
<li>设置 <code>busy_timeout</code>，写入冲突时自动等待而不是立刻报错；</li>
<li>每个进程内把连接池限制为 1，减少 SQLite 写锁竞争；</li>
<li>队列领取使用单条原子语句，避免长事务。</li>
</ul>
<h2>何时需要换数据库</h2>
<p>如果站点需要多台机器同时写入、复杂的全文检索或严格的行级权限，就应该考虑 PostgreSQL 或 MySQL。wmcms 把 SQL 集中在 <code>services</code> 层，未来替换数据层时影响范围可控。</p>
<h2>备份提示</h2>
<p>在 WAL 模式下，数据库文件旁边会有 <code>-wal</code> 与 <code>-shm</code> 文件。备份前执行一次 checkpoint 或直接停止服务后复制整个 <code>storage</code> 目录最稳妥。</p>`,
		},
		{
			Slug: "draft-theme-system", Title: "草稿：插件化主题系统设计",
			Category: "design", Tags: []string{"wmcms", "architecture"}, Status: models.StatusDraft,
			CreatedAt: created(1),
			Excerpt:   "主题目录、模板覆盖与静态资源解析的初步设计草案。",
			Body: `<p>这是一篇草稿，仅登录后台后可见。</p>
<h2>目标</h2>
<ul>
<li>主题放在独立目录，包含模板与静态资源清单；</li>
<li>允许只覆盖部分模板，其余回退到默认视图；</li>
<li>后台切换主题后无需重启 worker。</li>
</ul>
<p>实现上可以借助 webmango 的视图组件：在渲染前根据当前主题选择模板路径。</p>`,
		},
		{
			Slug: "next-multilingual-content", Title: "下周预告：多语言内容支持",
			Category: "content", Tags: []string{"wmcms", "go"}, Status: models.StatusScheduled,
			PublishedAt: &scheduledAt, CreatedAt: now.Add(-2 * time.Hour),
			Excerpt: "这篇文章被设置为 24 小时后定时发布，用来演示调度进程与队列进程的协作。",
			Body: `<p>这是定时发布的演示文章：创建时状态为 <code>scheduled</code>，发布时间设置为 24 小时后。</p>
<h2>到点后会发生什么</h2>
<ol>
<li><code>wmcms schedule:run</code> 或调度进程发现文章已到期，派发 <code>article.publish</code> 队列任务；</li>
<li>队列进程领取任务并调用文章服务，把状态改为 <code>published</code>；</li>
<li><code>article.published</code> 事件被触发，监听器写入日志；</li>
<li>文章出现在首页、RSS 与 Sitemap 中。</li>
</ol>
<p>你可以在后台把发布时间改到过去，或直接执行一次调度与队列命令来提前体验整个流程。</p>`,
		},
	}
}
