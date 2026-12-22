package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/momochong0/wmcms/models"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (s *Products) Catalog(ctx context.Context) ([]models.CatalogEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,kind,name,english,coalesce(parent_id,0),fields FROM catalog ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.CatalogEntry
	for rows.Next() {
		var e models.CatalogEntry
		if err = rows.Scan(&e.ID, &e.Kind, &e.Name, &e.English, &e.Parent, &e.Fields); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s *Products) SaveEntry(ctx context.Context, e models.CatalogEntry) (int64, error) {
	e.Name = strings.TrimSpace(e.Name)
	e.English = strings.TrimSpace(e.English)
	if e.Name == "" || len(e.Name) > 240 || len(e.English) > 240 || (e.Kind != "category" && e.Kind != "brand" && e.Kind != "template") {
		return 0, ValidationErrors{"name": "请填写有效名称及类型"}
	}
	if e.Kind != "category" {
		e.Parent = 0
	}
	if e.Kind != "template" {
		e.Fields = ""
	} else {
		fields, ok := productOptions(e.Fields, 60)
		if !ok || fields == "" || strings.Contains(fields, "=") {
			return 0, ValidationErrors{"fields": "模板需填写参数名，每行一项，不能包含等号"}
		}
		e.Fields = fields
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if e.Parent != 0 {
		var valid bool
		err = tx.QueryRowContext(ctx, `WITH RECURSIVE parents(id,parent_id) AS (SELECT id,parent_id FROM catalog WHERE id=? AND kind='category' UNION SELECT c.id,c.parent_id FROM catalog c JOIN parents p ON p.parent_id=c.id) SELECT count(*)>0 AND count(*) FILTER(WHERE id=?)=0 FROM parents`, e.Parent, e.ID).Scan(&valid)
		if err != nil {
			return 0, err
		}
		if !valid {
			return 0, ValidationErrors{"parent": "上级分类不存在或形成循环"}
		}
	}
	if e.ID != 0 && e.Kind == "template" {
		var used bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM products p JOIN catalog c ON c.id=p.template_id WHERE c.id=? AND c.fields<>?)", e.ID, e.Fields).Scan(&used)
		if err != nil {
			return 0, err
		}
		if used {
			return 0, ValidationErrors{"fields": "模板已被使用，请新建模板后再调整字段"}
		}
	}
	stmt := "INSERT INTO catalog(name,english,parent_id,fields,kind) VALUES(?,?,nullif(?,0),?,?)"
	args := []any{e.Name, e.English, e.Parent, e.Fields, e.Kind}
	if e.ID != 0 {
		stmt = "UPDATE catalog SET name=?,english=?,parent_id=nullif(?,0),fields=? WHERE kind=? AND id=?"
		args = append(args, e.ID)
	}
	err = tx.QueryRowContext(ctx, stmt+" RETURNING id", args...).Scan(&e.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, ValidationErrors{"name": "同类名称已存在"}
		}
		return 0, err
	}
	return e.ID, tx.Commit()
}
func (s *Products) DeleteEntry(ctx context.Context, id int64) error {
	r, err := s.db.ExecContext(ctx, "DELETE FROM catalog WHERE id=?", id)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ValidationErrors{"id": "仍有子分类或产品使用该项目"}
		}
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func validateCatalog(ctx context.Context, tx *sql.Tx, p *models.Product) ([]int64, error) {
	p.EnglishName = strings.TrimSpace(p.EnglishName)
	if len(p.EnglishName) > 300 || len(p.EnglishDescription) > 30000 || len(p.EnglishLead)+len(p.EnglishOrigin)+len(p.EnglishTerms) > 1500 {
		return nil, ValidationErrors{"translation": "英文内容过长"}
	}
	var fields string
	for kind, id := range map[string]int64{"category": p.CategoryID, "brand": p.BrandID, "template": p.TemplateID} {
		if id == 0 {
			continue
		}
		var value string
		err := tx.QueryRowContext(ctx, "SELECT fields FROM catalog WHERE id=? AND kind=?", id, kind).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ValidationErrors{"catalog": "请选择有效的分类、品牌和模板"}
		}
		if err != nil {
			return nil, err
		}
		if kind == "template" {
			fields = value
		}
	}
	values := map[string]string{}
	var ordered []string
	for line := range strings.SplitSeq(p.Parameters, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" || values[k] != "" || len(values) >= 50 || utf8.RuneCountInString(k) > 60 || utf8.RuneCountInString(v) > 200 {
			return nil, ValidationErrors{"parameters": "参数请按 名称=值 填写，最多 50 项且不能重名"}
		}
		values[k] = v
		ordered = append(ordered, k)
	}
	if fields != "" {
		ordered = strings.Split(fields, "\n")
		if len(ordered) != len(values) {
			return nil, ValidationErrors{"parameters": "请按模板完整填写参数：" + fields}
		}
	}
	var lines []string
	for _, key := range ordered {
		if values[key] == "" {
			return nil, ValidationErrors{"parameters": "缺少参数：" + key}
		}
		lines = append(lines, key+"="+values[key])
	}
	p.Parameters = strings.Join(lines, "\n")
	var ids []int64
	seen := map[int64]bool{}
	for _, raw := range strings.FieldsFunc(p.Gallery, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' || r == '\r' }) {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 || seen[id] || len(ids) >= 24 {
			return nil, ValidationErrors{"gallery": "图片编号无效、重复或超过 24 张"}
		}
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM media WHERE id=?)", id).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, ValidationErrors{"gallery": fmt.Sprintf("媒体 #%d 不存在", id)}
		}
		ids = append(ids, id)
		seen[id] = true
	}
	return ids, nil
}

const catalogColumns = `,details,coalesce(category_id,0),coalesce(brand_id,0),coalesce(template_id,0),parameters,en_name,en_description,en_lead,en_origin,en_terms,
 coalesce((SELECT name FROM catalog WHERE id=products.category_id),''),coalesce((SELECT name FROM catalog WHERE id=products.brand_id),''),
 coalesce((SELECT group_concat(media_id,',' ORDER BY position) FROM product_images WHERE product_id=products.id),''),
 coalesce((SELECT group_concat(filename,',' ORDER BY position) FROM product_images JOIN media ON media.id=media_id WHERE product_id=products.id),'')`

// 本地化目录名称，未填写译名时保留原名。
func localizedCatalogColumns() string {
	return strings.ReplaceAll(catalogColumns, "SELECT name FROM catalog", "SELECT coalesce(nullif(english,''),name) FROM catalog")
}

func (s *Products) PublicDetail(ctx context.Context, id int64, english bool) (models.Product, error) {
	columns := catalogColumns
	filter := " WHERE id=? AND status='published'"
	if english {
		columns = localizedCatalogColumns()
		filter += " AND en_name<>''"
	}
	p, err := scanProduct(s.db.QueryRowContext(ctx, "SELECT id,"+productColumns+",revision"+columns+" FROM products"+filter, id))
	if err == nil && english {
		p.Translate()
		if p.Details.EnParams != "" {
			p.Parameters = p.Details.EnParams
		}
	}
	return p, err
}

type ProductFilter struct {
	Range, Min, Max, Synonyms                string
	Second, SecondValue                      string
	Query, Category, Brand, Parameter, Value string
	English, MissingEnglish                  bool
}

func (s *Products) Search(ctx context.Context, public bool, page int, f ProductFilter) ([]models.Product, int, error) {
	var args []any
	where := " WHERE NOT EXISTS(SELECT 1 FROM product_trash WHERE product_id=products.id)"
	if public {
		where += " AND status='published'"
	}
	if f.English {
		where += " AND en_name<>''"
	}
	if !public && f.MissingEnglish {
		where += " AND (en_name='' OR (description<>'' AND en_description=''))"
	}
	if f.Query != "" {
		where += " AND ("
		for i, k := range f.keywords() {
			if i > 0 {
				where += " OR "
			}
			where += "instr(lower(name||' '||model||' '||sku||' '||en_name),lower(?))>0"
			args = append(args, k)
		}
		where += ")"
	}
	if f.Category != "" {
		where += ` AND category_id IN (WITH RECURSIVE tree(id) AS (SELECT id FROM catalog WHERE kind='category' AND id=? UNION SELECT c.id FROM catalog c JOIN tree ON c.parent_id=tree.id) SELECT id FROM tree)`
		args = append(args, f.Category)
	}
	if f.Brand != "" {
		where += " AND brand_id=?"
		args = append(args, f.Brand)
	}
	paramColumn := "parameters"
	if f.English {
		paramColumn = "coalesce(nullif(json_extract(details,'$.EnParams'),''),parameters)"
	}
	clause, values := f.numeric(paramColumn)
	where += clause
	args = append(args, values...)
	for _, pair := range [][2]string{{f.Parameter, f.Value}, {f.Second, f.SecondValue}} {
		if pair[0] != "" {
			where += " AND instr(char(10)||" + paramColumn + "||char(10),char(10)||?||'='||?||char(10))>0"
			args = append(args, pair[0], pair[1])
		}
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM products"+where, args...).Scan(&n); err != nil {
		return nil, 0, err
	}
	columns := catalogColumns
	if f.English {
		columns = localizedCatalogColumns()
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,"+productColumns+",revision"+columns+" FROM products"+where+" ORDER BY id DESC LIMIT 12 OFFSET ?", append(args, (max(1, min(page, (n+11)/12))-1)*12)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []models.Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, 0, err
		}
		if f.English {
			p.Translate()
		}
		out = append(out, p)
	}
	return out, n, rows.Err()
}
func (s *Products) PublishedLinks(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,en_name<>'' FROM products WHERE status='published'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var en bool
		if err := rows.Scan(&id, &en); err != nil {
			return nil, err
		}
		out[id] = en
	}
	return out, rows.Err()
}
