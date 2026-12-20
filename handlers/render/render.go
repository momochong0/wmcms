// Package render 在 webmango 单文件视图之上提供「页头 + 页面 + 页脚」的布局拼接、
// 公共模板数据注入与分页计算。webmango 的 View 每次只解析一个模板文件，
// 因此 wmcms 通过分别渲染 partials 再拼接的方式复用页头与页脚。
package render

import (
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

// Data 是传给模板的数据集合。模板中通过 .Key 读取顶层字段。
type Data map[string]any

// Renderer 持有前台与后台两套视图，以及组装公共数据所需的只读服务。
type Renderer struct {
	public        *webman.View
	admin         *webman.View
	settings      *services.Settings
	pages         *services.Pages
	notifications *services.Notifications
	basePath      string
	sitePrefix    string
}

// New 创建渲染器。viewDir 为资源目录（默认 resources/views），cache 为 true 时缓存已解析模板。
func New(basePath, viewDir string, cache bool, settings *services.Settings, pages *services.Pages, notifications *services.Notifications) *Renderer {
	if viewDir == "" {
		viewDir = "resources/views"
	}
	mk := func(sub string) *webman.View {
		return webman.NewView(webman.ViewConfig{
			Dir:   viewDir + "/" + sub,
			Ext:   ".html",
			Cache: cache,
		}, basePath)
	}
	return &Renderer{
		public:        mk("public"),
		admin:         mk("admin"),
		settings:      settings,
		pages:         pages,
		notifications: notifications,
		basePath:      basePath,
	}
}

// Site 返回合并默认值后的站点设置（数据库不可用时回退到默认值，保证错误页也能渲染）。
func (r *Renderer) Site(c *webman.Context) map[string]string {
	site := make(map[string]string, len(services.DefaultSettings))
	for k, v := range services.DefaultSettings {
		site[k] = v
	}
	if r.settings != nil {
		if all, err := r.settings.All(c.Request.Context()); err == nil {
			site = all
		}
	}
	return site
}

// baseData 构造所有页面共享的数据：站点设置、CSRF 令牌、当前用户、一次性提示与当前路径。
func (r *Renderer) baseData(c *webman.Context, kind string) Data {
	site := r.Site(c)
	d := Data{
		"Site":            site,
		"CSRF":            middleware.CSRFToken(c),
		"CurrentUser":     middleware.CurrentUser(c),
		"CurrentPath":     c.Path(),
		"Now":             time.Now(),
		"PageTitle":       "",
		"MetaDescription": site["site_description"],
		"MetaKeywords":    site["site_keywords"],
		"Canonical":       "",
		"Query":           "",
		"UnreadCount":     int64(0),
	}
	if fl := middleware.PopFlash(c); fl != nil {
		d["Flash"] = fl
	}
	if kind == "admin" && r.notifications != nil {
		if u, ok := d["CurrentUser"].(*models.User); ok && u != nil {
			if n, err := r.notifications.UnreadCount(c.Request.Context(), u.ID); err == nil {
				d["UnreadCount"] = n
			}
		}
	}
	if kind == "public" {
		var nav []models.Page
		if r.pages != nil {
			if list, err := r.pages.ListNav(c.Request.Context()); err == nil {
				nav = list
			}
		}
		if nav == nil {
			nav = []models.Page{}
		}
		d["NavPages"] = nav
	}
	return d
}

func merge(base Data, extra Data) Data {
	for k, v := range extra {
		base[k] = v
	}
	return base
}

// Public 渲染前台页面：partials/header + page + partials/footer。
func (r *Renderer) Public(c *webman.Context, status int, page string, data Data) error {
	d := merge(r.baseData(c, "public"), data)
	head, err := r.public.Render("partials/header", d)
	if err != nil {
		return err
	}
	body, err := r.public.Render(page, d)
	if err != nil {
		return err
	}
	foot, err := r.public.Render("partials/footer", d)
	if err != nil {
		return err
	}
	return c.HTML(status, head+body+foot)
}

// Admin 渲染后台页面：partials/header + page + partials/footer。
func (r *Renderer) Admin(c *webman.Context, status int, page string, data Data) error {
	d := merge(r.baseData(c, "admin"), data)
	head, err := r.admin.Render("partials/header", d)
	if err != nil {
		return err
	}
	body, err := r.admin.Render(page, d)
	if err != nil {
		return err
	}
	foot, err := r.admin.Render("partials/footer", d)
	if err != nil {
		return err
	}
	return c.HTML(status, head+body+foot)
}

// Standalone 渲染不带后台框架的独立页面（如登录页）。
func (r *Renderer) Standalone(c *webman.Context, status int, page string, data Data) error {
	d := merge(r.baseData(c, "auth"), data)
	body, err := r.admin.Render(page, d)
	if err != nil {
		return err
	}
	return c.HTML(status, body)
}

// Err 渲染前台错误页（404 等），仍保留站点页头页脚。
func (r *Renderer) Err(c *webman.Context, status int, title, message string) error {
	return r.Public(c, status, "404", Data{
		"PageTitle":  title,
		"ErrorTitle": title,
		"ErrorText":  message,
	})
}

// ---------- 分页 ----------

// PagerItem 是分页条中的一项：普通页码、当前页或省略号。
type PagerItem struct {
	Number   int
	URL      string
	Current  bool
	Ellipsis bool
}

// Pagination 是模板使用的分页信息。
type Pagination struct {
	Page       int
	PerPage    int
	Total      int
	TotalPages int
	HasPrev    bool
	HasNext    bool
	PrevURL    string
	NextURL    string
	Pages      []PagerItem
	Show       bool
}

// PageLink 生成带页码的地址；第 1 页返回不带 page 参数的原始地址。
func PageLink(base string, n int) string {
	if n <= 1 {
		return base
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "page=" + strconv.Itoa(n)
}

// Paginate 依据总数与每页数量计算分页信息。base 是保留现有查询参数（不含 page）的地址。
func Paginate(base string, page, perPage, total int) Pagination {
	if perPage < 1 {
		perPage = 10
	}
	if page < 1 {
		page = 1
	}
	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	p := Pagination{Page: page, PerPage: perPage, Total: total, TotalPages: totalPages}
	p.Show = totalPages > 1
	if page > 1 {
		p.HasPrev = true
		p.PrevURL = PageLink(base, page-1)
	}
	if page < totalPages {
		p.HasNext = true
		p.NextURL = PageLink(base, page+1)
	}

	// 页码窗口：页数较多时显示首页、末页与当前页附近，间隙用省略号表示。
	var nums []int
	add := func(n int) {
		if n < 1 || n > totalPages {
			return
		}
		for _, v := range nums {
			if v == n {
				return
			}
		}
		nums = append(nums, n)
	}
	if totalPages <= 7 {
		for i := 1; i <= totalPages; i++ {
			add(i)
		}
	} else {
		add(1)
		add(page - 1)
		add(page)
		add(page + 1)
		add(totalPages)
	}
	// 插入排序（数量很小）
	for i := 1; i < len(nums); i++ {
		for j := i; j > 0 && nums[j] < nums[j-1]; j-- {
			nums[j], nums[j-1] = nums[j-1], nums[j]
		}
	}
	prev := 0
	for _, n := range nums {
		if prev > 0 && n-prev > 1 {
			p.Pages = append(p.Pages, PagerItem{Ellipsis: true})
		}
		p.Pages = append(p.Pages, PagerItem{Number: n, URL: PageLink(base, n), Current: n == page})
		prev = n
	}
	return p
}

// ---------- 文本小工具 ----------

// Excerpt 把任意文本（可能包含 HTML 标签或实体）转为纯文本并按字符数截断。
func Excerpt(s string, max int) string {
	text := stripTags(s)
	text = html.UnescapeString(text)
	text = strings.Join(strings.Fields(text), " ")
	if max <= 0 {
		return text
	}
	r := []rune(text)
	if len(r) <= max {
		return text
	}
	return strings.TrimSpace(string(r[:max])) + "…"
}

func stripTags(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
			b.WriteByte(' ')
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// WithQuery 在 path 上附加查询参数（自动跳过空值），返回编码后的地址。
func WithQuery(path string, kv ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	enc := q.Encode()
	if enc == "" {
		return path
	}
	return path + "?" + enc
}
