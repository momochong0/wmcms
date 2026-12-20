package admin

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

// articleForm 是文章表单的原始字符串字段，便于校验失败时原样回填。
type articleForm struct {
	Title       string
	Slug        string
	Excerpt     string
	Body        string
	CoverImage  string
	Status      string
	CategoryID  string
	PublishedAt string
	Tags        string
}

const datetimeLayout = "2006-01-02T15:04"

func articleFormFromPost(c *webman.Context) articleForm {
	return articleForm{
		Title:       c.Post("title"),
		Slug:        c.Post("slug"),
		Excerpt:     c.Post("excerpt"),
		Body:        c.Post("body"),
		CoverImage:  strings.TrimSpace(c.Post("cover_image")),
		Status:      strings.TrimSpace(c.Post("status")),
		CategoryID:  strings.TrimSpace(c.Post("category_id")),
		PublishedAt: strings.TrimSpace(c.Post("published_at")),
		Tags:        c.Post("tags"),
	}
}

func articleFormFromArticle(a *models.Article) articleForm {
	f := articleForm{
		Title:      a.Title,
		Slug:       a.Slug,
		Excerpt:    a.Excerpt,
		Body:       a.Body,
		CoverImage: a.CoverImage,
		Status:     a.Status,
		Tags:       tagNames(a.Tags),
	}
	if a.CategoryID != nil {
		f.CategoryID = strconv.FormatInt(*a.CategoryID, 10)
	}
	if a.PublishedAt != nil {
		f.PublishedAt = a.PublishedAt.Local().Format(datetimeLayout)
	}
	return f
}

func tagNames(tags []models.Tag) string {
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	return strings.Join(names, ", ")
}

func splitTags(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', '，', '、', '\n', '\r':
			return true
		}
		return false
	})
}

// parseDateTime 解析 datetime-local 输入（本地时区）。空字符串返回 (nil, true)。
func parseDateTime(raw string) (*time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	layouts := []string{
		"2006-01-02T15:04",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
		"2006-01-02 15:04:05",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return &t, true
		}
	}
	return nil, false
}

// articleInputFromForm 把表单字段转换并校验为服务层输入。authorID 为 nil 时由服务层保留原作者。
func articleInputFromForm(f articleForm, authorID *int64) (services.ArticleInput, services.ValidationErrors) {
	errs := services.ValidationErrors{}
	in := services.ArticleInput{
		Title:      f.Title,
		Slug:       f.Slug,
		Excerpt:    f.Excerpt,
		Body:       f.Body,
		CoverImage: f.CoverImage,
		Status:     f.Status,
		AuthorID:   authorID,
		Tags:       splitTags(f.Tags),
	}
	if in.Status == "" {
		in.Status = models.StatusDraft
	}
	if f.CategoryID != "" {
		id, err := strconv.ParseInt(f.CategoryID, 10, 64)
		if err != nil || id <= 0 {
			errs.Add("category_id", "请选择有效的分类")
		} else {
			in.CategoryID = &id
		}
	}
	pub, ok := parseDateTime(f.PublishedAt)
	if !ok {
		errs.Add("published_at", "发布时间格式不正确，应为 2026-01-02T15:04 形式")
	} else {
		in.PublishedAt = pub
	}
	return in, errs
}

func (h *Handler) renderArticleForm(c *webman.Context, status int, editing bool, articleID int64, existing *models.Article, form articleForm, errs map[string]string) error {
	ctx := c.Request.Context()
	cats, err := h.categories.List(ctx)
	if err != nil {
		return err
	}
	mediaList, err := h.media.List(ctx)
	if err != nil {
		return err
	}
	if errs == nil {
		errs = map[string]string{}
	}
	title := "新建文章"
	action := "/admin/articles"
	if editing {
		title = "编辑文章"
		action = fmt.Sprintf("/admin/articles/%d", articleID)
	}
	data := render.Data{
		"PageTitle":   title,
		"ActiveNav":   "articles",
		"Editing":     editing,
		"ArticleID":   articleID,
		"Form":        form,
		"Errors":      errs,
		"HasErrors":   len(errs) > 0,
		"Action":      action,
		"Categories":  cats,
		"Statuses":    statusOptions(),
		"MediaList":   mediaList,
		"ArticleSlug": "",
	}
	if existing != nil && existing.Status == models.StatusPublished {
		data["ArticleSlug"] = existing.Slug
	}
	return h.render.Admin(c, status, "article_form", data)
}

// ArticlesIndex 文章列表：支持按状态、关键词与分类筛选并分页。
func (h *Handler) ArticlesIndex(c *webman.Context) error {
	ctx := c.Request.Context()
	status := strings.TrimSpace(c.Query("status"))
	if status != "" && !models.ValidArticleStatus(status) {
		status = ""
	}
	q := truncate(strings.TrimSpace(c.Query("q")), 100)
	catSlug := strings.TrimSpace(c.Query("category"))
	page := c.QueryInt("page", 1)

	f := services.ArticleFilter{Status: status, Query: q, CategorySlug: catSlug, Page: page, PerPage: perPage}
	list, err := h.articles.List(ctx, f)
	if err != nil {
		return err
	}
	params := url.Values{}
	if status != "" {
		params.Set("status", status)
	}
	if q != "" {
		params.Set("q", q)
	}
	if catSlug != "" {
		params.Set("category", catSlug)
	}
	base := "/admin/articles"
	if enc := params.Encode(); enc != "" {
		base += "?" + enc
	}
	pg := render.Paginate(base, list.Page, list.PerPage, list.Total)
	if pg.Page != list.Page {
		f.Page = pg.Page
		list, err = h.articles.List(ctx, f)
		if err != nil {
			return err
		}
		pg = render.Paginate(base, list.Page, list.PerPage, list.Total)
	}

	counts, err := h.articles.CountByStatus(ctx)
	if err != nil {
		return err
	}
	cats, err := h.categories.List(ctx)
	if err != nil {
		return err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	return h.render.Admin(c, http.StatusOK, "articles", render.Data{
		"PageTitle":  "文章管理",
		"ActiveNav":  "articles",
		"Articles":   list.Items,
		"Pagination": pg,
		"Counts":     counts,
		"TotalCount": total,
		"Categories": cats,
		"Statuses":   statusOptions(),
		"Filter": map[string]string{
			"Status":   status,
			"Query":    q,
			"Category": catSlug,
		},
	})
}

// ArticleCreate 显示新建文章表单。
func (h *Handler) ArticleCreate(c *webman.Context) error {
	form := articleForm{Status: models.StatusDraft, CategoryID: strings.TrimSpace(c.Query("category_id"))}
	return h.renderArticleForm(c, http.StatusOK, false, 0, nil, form, nil)
}

// ArticleStore 保存新文章；校验失败时以 422 状态回填表单。
func (h *Handler) ArticleStore(c *webman.Context) error {
	ctx := c.Request.Context()
	form := articleFormFromPost(c)
	var authorID *int64
	if u := h.currentUser(c); u != nil {
		id := u.ID
		authorID = &id
	}
	in, errs := articleInputFromForm(form, authorID)
	if errs.HasErrors() {
		return h.renderArticleForm(c, http.StatusUnprocessableEntity, false, 0, nil, form, fieldErrors(errs))
	}
	art, err := h.articles.Create(ctx, in)
	if err != nil {
		if verrs, ok := validationErrors(err); ok {
			return h.renderArticleForm(c, http.StatusUnprocessableEntity, false, 0, nil, form, fieldErrors(mergeErrors(errs, verrs)))
		}
		return err
	}
	subjectID := art.ID
	h.recordAudit(c, h.currentUser(c), "article.create", fmt.Sprintf("创建文章「%s」(%s)", art.Title, art.Status), "article", &subjectID)
	if art.Status == models.StatusPublished {
		h.notifyAdmins(c, "info", "文章已发布", fmt.Sprintf("文章「%s」已发布", art.Title), "/article/"+art.Slug)
	}
	h.logInfo("后台创建文章 #%d「%s」(status=%s)", art.ID, art.Title, art.Status)
	return h.flash(c, "/admin/articles", middleware.FlashSuccess, fmt.Sprintf("文章「%s」已创建", art.Title))
}

// ArticleEdit 显示编辑文章表单。
func (h *Handler) ArticleEdit(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("文章不存在")
	}
	art, err := h.articles.GetByID(ctx, id)
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("文章不存在")
	}
	if err != nil {
		return err
	}
	return h.renderArticleForm(c, http.StatusOK, true, art.ID, art, articleFormFromArticle(art), nil)
}

// ArticleUpdate 更新文章；校验失败时以 422 状态回填表单。
func (h *Handler) ArticleUpdate(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("文章不存在")
	}
	existing, err := h.articles.GetByID(ctx, id)
	if errors.Is(err, services.ErrNotFound) {
		return webman.NotFound("文章不存在")
	}
	if err != nil {
		return err
	}
	form := articleFormFromPost(c)
	in, errs := articleInputFromForm(form, nil)
	if errs.HasErrors() {
		return h.renderArticleForm(c, http.StatusUnprocessableEntity, true, id, existing, form, fieldErrors(errs))
	}
	art, err := h.articles.Update(ctx, id, in)
	if err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return webman.NotFound("文章不存在")
		}
		if verrs, ok := validationErrors(err); ok {
			return h.renderArticleForm(c, http.StatusUnprocessableEntity, true, id, existing, form, fieldErrors(mergeErrors(errs, verrs)))
		}
		return err
	}
	subjectID := art.ID
	h.recordAudit(c, h.currentUser(c), "article.update", fmt.Sprintf("更新文章「%s」(%s)", art.Title, art.Status), "article", &subjectID)
	if existing.Status != models.StatusPublished && art.Status == models.StatusPublished {
		h.notifyAdmins(c, "info", "文章已发布", fmt.Sprintf("文章「%s」已发布", art.Title), "/article/"+art.Slug)
	}
	h.logInfo("后台更新文章 #%d「%s」(status=%s)", art.ID, art.Title, art.Status)
	return h.flash(c, fmt.Sprintf("/admin/articles/%d/edit", id), middleware.FlashSuccess, "文章已更新")
}

// ArticleDestroy 删除文章。
func (h *Handler) ArticleDestroy(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("文章不存在")
	}
	err := h.articles.Delete(ctx, id)
	if errors.Is(err, services.ErrNotFound) {
		return h.flash(c, "/admin/articles", middleware.FlashError, "文章不存在或已被删除")
	}
	if err != nil {
		return err
	}
	subjectID := id
	h.recordAudit(c, h.currentUser(c), "article.delete", "将文章移入回收站 #"+itoa(id), "article", &subjectID)
	h.logInfo("后台删除文章 #%d（移入回收站）", id)
	return h.flash(c, "/admin/articles", middleware.FlashSuccess, "文章已删除")
}

// ArticlesTrash 展示回收站中的软删除文章。
func (h *Handler) ArticlesTrash(c *webman.Context) error {
	ctx := c.Request.Context()
	page := c.QueryInt("page", 1)
	f := services.ArticleFilter{OnlyDeleted: true, Page: page, PerPage: perPage}
	list, err := h.articles.List(ctx, f)
	if err != nil {
		return err
	}
	base := "/admin/articles/trash"
	pg := render.Paginate(base, list.Page, list.PerPage, list.Total)
	if pg.Page != list.Page {
		f.Page = pg.Page
		list, err = h.articles.List(ctx, f)
		if err != nil {
			return err
		}
		pg = render.Paginate(base, list.Page, list.PerPage, list.Total)
	}
	return h.render.Admin(c, http.StatusOK, "articles_trash", render.Data{
		"PageTitle":  "文章回收站",
		"ActiveNav":  "articles",
		"Articles":   list.Items,
		"Pagination": pg,
	})
}

// ArticleRestore 从回收站恢复文章。
func (h *Handler) ArticleRestore(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return h.flash(c, "/admin/articles/trash", middleware.FlashError, "文章不存在或未被删除")
	}
	art, err := h.articles.Restore(ctx, id)
	if err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return h.flash(c, "/admin/articles/trash", middleware.FlashError, "文章不存在或未被删除")
		}
		return err
	}
	subjectID := art.ID
	h.recordAudit(c, h.currentUser(c), "article.restore", "从回收站恢复文章「"+art.Title+"」", "article", &subjectID)
	h.logInfo("后台恢复文章 #%d「%s」", art.ID, art.Title)
	return h.flash(c, "/admin/articles/trash", middleware.FlashSuccess, "文章「"+art.Title+"」已恢复")
}

// ArticleForceDelete 彻底删除回收站中的文章（不可恢复）。
func (h *Handler) ArticleForceDelete(c *webman.Context) error {
	ctx := c.Request.Context()
	id, ok := parseID(c.Param("id"))
	if !ok {
		return h.flash(c, "/admin/articles/trash", middleware.FlashError, "文章不存在或未被删除")
	}
	if err := h.articles.ForceDelete(ctx, id); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			return h.flash(c, "/admin/articles/trash", middleware.FlashError, "文章不存在或未被删除")
		}
		return err
	}
	subjectID := id
	h.recordAudit(c, h.currentUser(c), "article.force_delete", "彻底删除回收站文章 #"+itoa(id), "article", &subjectID)
	h.logInfo("后台彻底删除文章 #%d", id)
	return h.flash(c, "/admin/articles/trash", middleware.FlashSuccess, "文章已彻底删除")
}
