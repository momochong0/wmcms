package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/validation"
)

type Products struct{ db *sql.DB }

func NewProducts(db *sql.DB) *Products { return &Products{db} }

const productColumns = "name,model,sku,description,specs,units,moq,lead_time,origin,terms,status"

func scanProduct(row interface{ Scan(...any) error }) (models.Product, error) {
	var p models.Product
	var filenames, details string
	err := row.Scan(&p.ID, &p.Name, &p.Model, &p.SKU, &p.Description, &p.Specs, &p.Units, &p.MOQ, &p.LeadTime, &p.Origin, &p.Terms, &p.Status, &p.Revision, &details, &p.CategoryID, &p.BrandID, &p.TemplateID, &p.Parameters, &p.EnglishName, &p.EnglishDescription, &p.EnglishLead, &p.EnglishOrigin, &p.EnglishTerms, &p.Category, &p.Brand, &p.Gallery, &filenames)
	if err == nil {
		err = json.Unmarshal([]byte(details), &p.Details)
	}
	if filenames != "" {
		p.Images = strings.Split(filenames, ",")
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return p, err
}

func productByID(ctx context.Context, db dbtx, id int64) (models.Product, error) {
	return scanProduct(db.QueryRowContext(ctx, "SELECT id,"+productColumns+",revision"+catalogColumns+" FROM products WHERE id=?", id))
}

func (s *Products) Get(ctx context.Context, id int64, public bool) (models.Product, error) {
	p, err := productByID(ctx, s.db, id)
	if err == nil && public && p.Status != "published" {
		return models.Product{}, ErrNotFound
	}
	return p, err
}

func (s *Products) List(ctx context.Context, public bool, page int) ([]models.Product, int, error) {
	return s.Search(ctx, public, page, ProductFilter{})
}

func productOptions(raw string, limit int) (string, bool) {
	var list []string
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if utf8.RuneCountInString(line) > limit || len(list) >= 50 || strings.ContainsRune(line, '\r') {
			return "", false
		}
		if !slices.Contains(list, line) {
			list = append(list, line)
		}
	}
	return strings.Join(list, "\n"), true
}

func (s *Products) Save(ctx context.Context, p models.Product) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := saveProduct(ctx, tx, p)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
func saveProduct(ctx context.Context, tx *sql.Tx, p models.Product) (int64, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Model = strings.TrimSpace(p.Model)
	p.SKU = strings.TrimSpace(p.SKU)
	v := validation.Make(map[string]any{"name": p.Name, "model": p.Model, "sku": p.SKU, "moq": p.MOQ, "status": p.Status, "description": p.Description, "lead": p.LeadTime, "origin": p.Origin, "terms": p.Terms}, validation.Rules{
		"name": "required|max:160", "model": "required|max:100", "sku": "required|max:100", "moq": "integer|min:1|max:1000000", "status": "required|in:draft,published,offline", "description": "max:10000", "lead": "max:120", "origin": "max:120", "terms": "max:240",
	}, validation.Labels(map[string]string{"name": "产品名称", "model": "型号", "sku": "SKU", "moq": "起订量", "status": "状态", "description": "产品说明", "lead": "交货周期", "origin": "原产地", "terms": "贸易条款"}))
	errs := v.Errors()
	var ok bool
	if p.Specs, ok = productOptions(p.Specs, 100); !ok {
		errs.Add("specs", "规格最多 50 行，每行最多 100 字")
	}
	if p.Units, ok = productOptions(p.Units, 24); !ok || p.Units == "" {
		errs.Add("units", "请填写单位，最多 50 行，每行最多 24 字")
	}
	if p.MOQ < 1 || p.MOQ > 1000000 {
		errs.Add("moq", "起订量须为 1 至 1000000 的整数")
	}
	if errs.HasErrors() {
		return 0, errs
	}
	images, err := validateCatalog(ctx, tx, &p)
	if err != nil {
		return 0, err
	}
	args := []any{p.Name, p.Model, p.SKU, p.Description, p.Specs, p.Units, p.MOQ, p.LeadTime, p.Origin, p.Terms, p.Status}
	stmt := "INSERT INTO products(" + productColumns + ") VALUES(?,?,?,?,?,?,?,?,?,?,?)"
	if p.ID != 0 {
		if err := saveRevision(ctx, tx, p.ID); err != nil {
			return 0, err
		}
		stmt = "UPDATE products SET (" + productColumns + ")=(?,?,?,?,?,?,?,?,?,?,?), revision=revision+1 WHERE id=?"
		args = append(args, p.ID)
	}
	var id int64
	err = tx.QueryRowContext(ctx, stmt+" RETURNING id", args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: products.sku") {
		return 0, ValidationErrors{"sku": "SKU 已被使用"}
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE products SET category_id=nullif(?,0),brand_id=nullif(?,0),template_id=nullif(?,0),parameters=?,en_name=?,en_description=?,en_lead=?,en_origin=?,en_terms=? WHERE id=?`, p.CategoryID, p.BrandID, p.TemplateID, p.Parameters, p.EnglishName, p.EnglishDescription, p.EnglishLead, p.EnglishOrigin, p.EnglishTerms, id)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM product_images WHERE product_id=?", id); err != nil {
		return 0, err
	}
	for pos, image := range images {
		if _, err = tx.ExecContext(ctx, "INSERT INTO product_images(product_id,media_id,position) VALUES(?,?,?)", id, image, pos); err != nil {
			return 0, err
		}
	}
	return id, saveDetails(ctx, tx, id, p)
}

func ApplyERPPrice(ctx context.Context, tx *sql.Tx, id int64, price, currency string) error {
	p, e := productByID(ctx, tx, id)
	if e != nil {
		return e
	}
	if p.Details.Price == price && p.Details.Currency == currency {
		return nil
	}
	p.Details.Price = price
	p.Details.Currency = currency
	_, e = saveProduct(ctx, tx, p)
	return e
}
