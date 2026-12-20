package services

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/momochong0/webmango/go/event"
	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/events"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/validation"
)

const (
	excerptRunes     = 160
	maxExcerptRunes  = 500
	maxTitleRunes    = 200
	maxTagNameRunes  = 40
	maxTagnamesPerAr = 20
)

var (
	htmlTagPattern  = regexp.MustCompile(`(?s)<[^>]*>`)
	mediaURLPattern = regexp.MustCompile(`^/media/[a-f0-9]{32}\.(jpg|png|gif|webp)$`)
)

// Articles 提供文章的查询、写入、发布与定时发布逻辑。
type Articles struct {
	db     *sql.DB
	events *event.Dispatcher
	logger *webman.Logger
}

// NewArticles 创建文章服务。
func NewArticles(db *sql.DB, d *event.Dispatcher, logger *webman.Logger) *Articles {
	return &Articles{db: db, events: d, logger: logger}
}

// ArticleFilter 是文章列表查询条件。空的 Status 表示不限状态（后台使用）。
type ArticleFilter struct {
	Status        string
	CategorySlug  string
	TagSlug       string
	Query         string
	PublishedOnly bool
	OnlyDeleted   bool // 仅查询回收站中的软删除文章
	WithDeleted   bool // 同时包含已软删除文章
	Page          int
	PerPage       int
	Sort          string // newest（默认）| oldest | popular
}

// ArticleList 是分页后的文章列表。
type ArticleList struct {
	Items   []models.Article
	Total   int
	Page    int
	PerPage int
}

// ArticleInput 是创建或更新文章时提交的数据。
type ArticleInput struct {
	Title       string
	Slug        string
	Excerpt     string
	Body        string
	CoverImage  string
	Status      string
	CategoryID  *int64
	AuthorID    *int64
	Tags        []string
	PublishedAt *time.Time
}

// Emit 触发领域事件（同步）。
func (s *Articles) emit(name string, payload any) {
	if s.events == nil {
		return
	}
	s.events.Emit(name, payload)
}

func (s *Articles) emitArticle(name string, art *models.Article) {
	s.emit(name, events.ArticleEvent{Article: art, At: time.Now()})
}

func (s *Articles) logError(format string, args ...any) {
	if s.logger != nil {
		s.logger.Errorf(format, args...)
	}
}

const articleSelect = `SELECT a.id, a.title, a.slug, a.excerpt, a.body, a.cover_image, a.status,
	a.category_id, COALESCE(c.name, ''), COALESCE(c.slug, ''),
	a.author_id, COALESCE(u.name, ''), a.views, a.published_at, a.created_at, a.updated_at, a.deleted_at
	FROM articles a
	LEFT JOIN categories c ON c.id = a.category_id
	LEFT JOIN users u ON u.id = a.author_id`

func scanArticle(sc interface{ Scan(dest ...any) error }) (models.Article, error) {
	var a models.Article
	var catID, authorID sql.NullInt64
	var pub, deleted sql.NullInt64
	var created, updated int64
	err := sc.Scan(&a.ID, &a.Title, &a.Slug, &a.Excerpt, &a.Body, &a.CoverImage, &a.Status,
		&catID, &a.CategoryName, &a.CategorySlug,
		&authorID, &a.AuthorName, &a.Views, &pub, &created, &updated, &deleted)
	if err != nil {
		return a, err
	}
	if catID.Valid {
		a.CategoryID = ptrInt64(catID.Int64)
	}
	if authorID.Valid {
		a.AuthorID = ptrInt64(authorID.Int64)
	}
	a.PublishedAt = timePtrFromNull(pub)
	a.DeletedAt = timePtrFromNull(deleted)
	a.CreatedAt = timeFromUnix(created)
	a.UpdatedAt = timeFromUnix(updated)
	a.Tags = []models.Tag{}
	return a, nil
}

// List 按条件分页查询文章，并为每篇文章填充标签。
func (s *Articles) List(ctx context.Context, f ArticleFilter) (*ArticleList, error) {
	page := f.Page
	if page < 1 {
		page = 1
	}
	perPage := f.PerPage
	if perPage < 1 {
		perPage = 10
	}
	if perPage > 100 {
		perPage = 100
	}

	var where []string
	var args []any
	switch {
	case f.OnlyDeleted:
		where = append(where, "a.deleted_at IS NOT NULL")
	case !f.WithDeleted:
		where = append(where, "a.deleted_at IS NULL")
	}
	if f.PublishedOnly {
		where = append(where, "a.status = ? AND (a.published_at IS NULL OR a.published_at <= ?)")
		args = append(args, models.StatusPublished, time.Now().Unix())
	}
	if f.Status != "" {
		where = append(where, "a.status = ?")
		args = append(args, f.Status)
	}
	if f.CategorySlug != "" {
		where = append(where, "c.slug = ?")
		args = append(args, f.CategorySlug)
	}
	if f.TagSlug != "" {
		where = append(where, "EXISTS (SELECT 1 FROM article_tags at JOIN tags t ON t.id = at.tag_id WHERE at.article_id = a.id AND t.slug = ?)")
		args = append(args, f.TagSlug)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + escapeLike(q) + "%"
		where = append(where, `(a.title LIKE ? ESCAPE '\' OR a.excerpt LIKE ? ESCAPE '\' OR a.body LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	from := ` FROM articles a LEFT JOIN categories c ON c.id = a.category_id LEFT JOIN users u ON u.id = a.author_id`
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*)"+from+whereSQL, args...).Scan(&total); err != nil {
		return nil, err
	}

	order := "COALESCE(a.published_at, a.created_at) DESC, a.id DESC"
	switch f.Sort {
	case "oldest":
		order = "COALESCE(a.published_at, a.created_at) ASC, a.id ASC"
	case "popular":
		order = "a.views DESC, a.id DESC"
	}

	query := `SELECT a.id, a.title, a.slug, a.excerpt, a.body, a.cover_image, a.status,
		a.category_id, COALESCE(c.name, ''), COALESCE(c.slug, ''),
		a.author_id, COALESCE(u.name, ''), a.views, a.published_at, a.created_at, a.updated_at, a.deleted_at` +
		from + whereSQL + " ORDER BY " + order + " LIMIT ? OFFSET ?"
	args = append(args, perPage, (page-1)*perPage)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	items := make([]models.Article, 0, perPage)
	for rows.Next() {
		a, err := scanArticle(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := s.attachTags(ctx, items); err != nil {
		return nil, err
	}
	return &ArticleList{Items: items, Total: total, Page: page, PerPage: perPage}, nil
}

// attachTags 批量加载文章标签，避免 N+1 查询。
func (s *Articles) attachTags(ctx context.Context, items []models.Article) error {
	if len(items) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(items)), ",")
	args := make([]any, 0, len(items))
	for i := range items {
		args = append(args, items[i].ID)
		items[i].Tags = []models.Tag{}
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT at.article_id, t.id, t.name, t.slug, t.created_at
		 FROM article_tags at JOIN tags t ON t.id = at.tag_id
		 WHERE at.article_id IN (`+placeholders+`)
		 ORDER BY t.name COLLATE NOCASE ASC, t.id ASC`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	byArticle := map[int64][]models.Tag{}
	for rows.Next() {
		var articleID int64
		var t models.Tag
		var created int64
		if err := rows.Scan(&articleID, &t.ID, &t.Name, &t.Slug, &created); err != nil {
			return err
		}
		t.CreatedAt = timeFromUnix(created)
		byArticle[articleID] = append(byArticle[articleID], t)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if ts, ok := byArticle[items[i].ID]; ok {
			items[i].Tags = ts
		}
	}
	return nil
}

func (s *Articles) articleByID(ctx context.Context, id int64, withDeleted bool) (*models.Article, error) {
	q := articleSelect + ` WHERE a.id = ?`
	if !withDeleted {
		q += ` AND a.deleted_at IS NULL`
	}
	a, err := scanArticle(s.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	items := []models.Article{a}
	if err := s.attachTags(ctx, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// GetByID 按 ID 查询未删除的文章（不限状态）。
func (s *Articles) GetByID(ctx context.Context, id int64) (*models.Article, error) {
	return s.articleByID(ctx, id, false)
}

// GetByIDWithDeleted 按 ID 查询文章，包含回收站中的软删除记录。
func (s *Articles) GetByIDWithDeleted(ctx context.Context, id int64) (*models.Article, error) {
	return s.articleByID(ctx, id, true)
}

// GetPublishedBySlug 按 slug 查询已发布且已到发布时间的文章。
func (s *Articles) GetPublishedBySlug(ctx context.Context, slug string) (*models.Article, error) {
	a, err := scanArticle(s.db.QueryRowContext(ctx,
		articleSelect+` WHERE a.slug = ? AND a.status = ? AND a.deleted_at IS NULL AND (a.published_at IS NULL OR a.published_at <= ?)`,
		slug, models.StatusPublished, time.Now().Unix()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	items := []models.Article{a}
	if err := s.attachTags(ctx, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// prepareArticle 校验并规范化文章输入（包括 slug 唯一性与发布时间规则）。
// 必须传入事务或 *sql.DB 以执行唯一性查询。
func (s *Articles) prepareArticle(ctx context.Context, q dbtx, existing *models.Article, in ArticleInput) (ArticleInput, ValidationErrors, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Status = strings.TrimSpace(in.Status)
	if in.Status == "" {
		in.Status = models.StatusDraft
	}
	in.CoverImage = strings.TrimSpace(in.CoverImage)

	// 标题、状态与封面图统一走校验器；封面图使用局部自定义规则，保持原有中文提示。
	v := validation.Make(
		map[string]any{"title": in.Title, "status": in.Status, "cover_image": in.CoverImage},
		validation.Rules{
			"title":       "required|string|max:200",
			"status":      "in:" + strings.Join(models.ArticleStatuses, ","),
			"cover_image": "media_url",
		},
		validation.Labels(map[string]string{"title": "标题", "status": "文章状态", "cover_image": "封面图"}),
		validation.Messages(map[string]string{
			"title.required": "标题不能为空",
			"title.max":      "标题不能超过 200 个字符",
			"status.in":      "未知的文章状态",
		}),
		validation.WithRule("media_url", func(rc validation.RuleContext) string {
			s, _ := rc.Value.(string)
			if s != "" && !mediaURLPattern.MatchString(s) {
				return "封面图必须来自媒体库（/media/ 下的图片）"
			}
			return ""
		}),
	)
	errs := v.Errors()

	// slug：显式填写时以填写内容为准（自动规范化），否则从标题生成。
	slugRaw := strings.TrimSpace(in.Slug)
	base := models.Slugify(slugRaw)
	if base == "" {
		base = models.Slugify(in.Title)
	}
	if base == "" {
		base = models.HashSlug("article", in.Title)
	}
	excludeID := int64(0)
	if existing != nil {
		excludeID = existing.ID
	}
	slug, err := uniqueSlug(ctx, q, "articles", base, excludeID)
	if err != nil {
		return in, nil, err
	}
	in.Slug = slug

	in.Excerpt = strings.TrimSpace(in.Excerpt)
	if in.Excerpt == "" {
		in.Excerpt = deriveExcerpt(in.Body)
	} else if utf8.RuneCountInString(in.Excerpt) > maxExcerptRunes {
		in.Excerpt = truncateRunes(in.Excerpt, maxExcerptRunes)
	}

	if in.CategoryID != nil {
		if *in.CategoryID <= 0 {
			in.CategoryID = nil
		} else {
			var one int
			err := q.QueryRowContext(ctx, `SELECT 1 FROM categories WHERE id = ?`, *in.CategoryID).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				errs.Add("category_id", "所选分类不存在")
			} else if err != nil {
				return in, nil, err
			}
		}
	}

	// 标签：去空白、去重并限制数量。
	cleanedTags := make([]string, 0, len(in.Tags))
	seen := map[string]bool{}
	for _, raw := range in.Tags {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		name = truncateRunes(name, maxTagNameRunes)
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		cleanedTags = append(cleanedTags, name)
	}
	if len(cleanedTags) > maxTagnamesPerAr {
		cleanedTags = cleanedTags[:maxTagnamesPerAr]
	}
	in.Tags = cleanedTags

	// 发布时间与状态规则。
	now := time.Now()
	var pub *time.Time
	if in.PublishedAt != nil {
		p := in.PublishedAt.Truncate(time.Second)
		pub = &p
	}
	switch in.Status {
	case models.StatusPublished:
		if pub == nil {
			// 普通编辑保留原有发布时间；但如果原时间是未来（原为定时文章）或不存在，则立即发布。
			if existing != nil && existing.PublishedAt != nil && !existing.PublishedAt.After(now) {
				p := existing.PublishedAt.Truncate(time.Second)
				pub = &p
			} else {
				p := now.Truncate(time.Second)
				pub = &p
			}
		} else if pub.After(now.Add(2 * time.Minute)) {
			errs.Add("published_at", "已发布文章的发布时间不能晚于当前时间；如需定时发布请选择「定时发布」")
		}
	case models.StatusScheduled:
		if pub == nil {
			errs.Add("published_at", "定时发布需要填写未来的发布时间")
		} else if !pub.After(now) {
			errs.Add("published_at", "定时发布时间必须晚于当前时间")
		}
	}
	in.PublishedAt = pub
	return in, errs, nil
}

// deriveExcerpt 从 HTML 正文生成纯文本摘要。
func deriveExcerpt(body string) string {
	text := htmlTagPattern.ReplaceAllString(body, " ")
	text = html.UnescapeString(text)
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	r := []rune(text)
	if len(r) > excerptRunes {
		return strings.TrimSpace(string(r[:excerptRunes])) + "…"
	}
	return text
}

// replaceTagsTx 在事务内重建文章的标签关联，必要时创建新标签。
func (s *Articles) replaceTagsTx(ctx context.Context, tx *sql.Tx, articleID int64, names []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM article_tags WHERE article_id = ?`, articleID); err != nil {
		return err
	}
	now := time.Now().Unix()
	seen := map[int64]bool{}
	for _, name := range names {
		base := models.Slugify(name)
		if base == "" {
			base = models.HashSlug("tag", name)
		}
		if len(base) > 80 {
			base = strings.TrimRight(base[:80], "-")
		}
		var tagID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE slug = ?`, base).Scan(&tagID)
		if errors.Is(err, sql.ErrNoRows) {
			res, ierr := tx.ExecContext(ctx, `INSERT INTO tags(name, slug, created_at) VALUES(?,?,?)`, name, base, now)
			if ierr != nil {
				return ierr
			}
			tagID, ierr = res.LastInsertId()
			if ierr != nil {
				return ierr
			}
		} else if err != nil {
			return err
		}
		if seen[tagID] {
			continue
		}
		seen[tagID] = true
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO article_tags(article_id, tag_id) VALUES(?,?)`, articleID, tagID); err != nil {
			return err
		}
	}
	return nil
}

// Create 创建文章；成功后触发 article.created，若直接发布还会触发 article.published。
func (s *Articles) Create(ctx context.Context, in ArticleInput) (*models.Article, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	prepared, verrs, err := s.prepareArticle(ctx, tx, nil, in)
	if err != nil {
		return nil, err
	}
	if verrs.HasErrors() {
		return nil, verrs
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO articles(title, slug, excerpt, body, cover_image, status, category_id, author_id, views, published_at, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,0,?,?,?)`,
		prepared.Title, prepared.Slug, prepared.Excerpt, prepared.Body, prepared.CoverImage, prepared.Status,
		nullableID(prepared.CategoryID), nullableID(prepared.AuthorID), nullableUnix(prepared.PublishedAt), now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := s.replaceTagsTx(ctx, tx, id, prepared.Tags); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	art, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.emitArticle(events.ArticleCreated, art)
	if art.Status == models.StatusPublished {
		s.emitArticle(events.ArticlePublished, art)
	}
	return art, nil
}

// Update 更新文章；状态从非发布变为发布时触发 article.published。
func (s *Articles) Update(ctx context.Context, id int64, in ArticleInput) (*models.Article, error) {
	existing, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.AuthorID == nil {
		in.AuthorID = existing.AuthorID
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	prepared, verrs, err := s.prepareArticle(ctx, tx, existing, in)
	if err != nil {
		return nil, err
	}
	if verrs.HasErrors() {
		return nil, verrs
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx,
		`UPDATE articles SET title=?, slug=?, excerpt=?, body=?, cover_image=?, status=?, category_id=?, author_id=?, published_at=?, updated_at=? WHERE id=?`,
		prepared.Title, prepared.Slug, prepared.Excerpt, prepared.Body, prepared.CoverImage, prepared.Status,
		nullableID(prepared.CategoryID), nullableID(prepared.AuthorID), nullableUnix(prepared.PublishedAt), now, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	if err := s.replaceTagsTx(ctx, tx, id, prepared.Tags); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	art, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.emitArticle(events.ArticleUpdated, art)
	if existing.Status != models.StatusPublished && art.Status == models.StatusPublished {
		s.emitArticle(events.ArticlePublished, art)
	}
	return art, nil
}

// Delete 软删除文章（移入回收站）；文章连同标签关联保留，可通过 Restore 恢复。
func (s *Articles) Delete(ctx context.Context, id int64) error {
	existing, err := s.GetByID(ctx, id)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	res, err := s.db.ExecContext(ctx, `UPDATE articles SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, now, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.emitArticle(events.ArticleDeleted, existing)
	return nil
}

// Restore 从回收站恢复已软删除的文章。
func (s *Articles) Restore(ctx context.Context, id int64) (*models.Article, error) {
	existing, err := s.GetByIDWithDeleted(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing.DeletedAt == nil {
		return existing, nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE articles SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL`, time.Now().Unix(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	art, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.emitArticle(events.ArticleUpdated, art)
	return art, nil
}

// ForceDelete 彻底删除回收站中的文章及其标签关联（不可恢复）。
func (s *Articles) ForceDelete(ctx context.Context, id int64) error {
	existing, err := s.GetByIDWithDeleted(ctx, id)
	if err != nil {
		return err
	}
	if existing.DeletedAt == nil {
		return ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM article_tags WHERE article_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM articles WHERE id = ? AND deleted_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.emitArticle(events.ArticleDeleted, existing)
	return nil
}

// IncrementViews 增加文章浏览量。
func (s *Articles) IncrementViews(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE articles SET views = views + 1 WHERE id = ? AND deleted_at IS NULL`, id)
	return err
}

// PublishScheduled 把一篇定时文章发布出去；若文章已不是定时状态则返回 false（幂等）。
func (s *Articles) PublishScheduled(ctx context.Context, id int64) (bool, error) {
	now := time.Now().Unix()
	// 保留原定的发布时间（此时必然 <= now）；若缺失则使用当前时间。
	res, err := s.db.ExecContext(ctx,
		`UPDATE articles SET status = ?,
			published_at = CASE WHEN published_at IS NOT NULL AND published_at <= ? THEN published_at ELSE ? END,
			updated_at = ?
		 WHERE id = ? AND status = ? AND deleted_at IS NULL`,
		models.StatusPublished, now, now, now, id, models.StatusScheduled)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	art, err := s.GetByID(ctx, id)
	if err != nil {
		return true, err
	}
	s.emitArticle(events.ArticlePublished, art)
	return true, nil
}

// DueScheduledIDs 返回发布时间已到（<= now）的定时文章 ID。
func (s *Articles) DueScheduledIDs(ctx context.Context, now time.Time) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM articles WHERE status = ? AND deleted_at IS NULL AND published_at IS NOT NULL AND published_at <= ? ORDER BY published_at ASC, id ASC`,
		models.StatusScheduled, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CountByStatus 返回各状态的文章数量（包含数量为 0 的状态）。
func (s *Articles) CountByStatus(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	for _, st := range models.ArticleStatuses {
		out[st] = 0
	}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM articles WHERE deleted_at IS NULL GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// TotalViews 返回全部文章浏览量之和。
func (s *Articles) TotalViews(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(views), 0) FROM articles WHERE deleted_at IS NULL`).Scan(&n)
	return n, err
}
