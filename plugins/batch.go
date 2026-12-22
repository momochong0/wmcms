package plugins

import (
	"encoding/csv"
	"fmt"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/validation"
	"io"
	"strconv"
	"strings"
)

const ProductHeader = "sku,name,model,moq,units,specs,description,origin,terms,lead_time,en_name,en_description"

func ParseProducts(raw string) ([]models.Product, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\ufeff")))
	head, e := r.Read()
	if e != nil || strings.Join(head, ",") != ProductHeader || len(head) != 12 {
		return nil, validation.Errors{"csv": "请使用导出文件的表头"}
	}
	var list []models.Product
	for n := 2; ; n++ {
		row, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil || n > 501 {
			return nil, validation.Errors{"csv": fmt.Sprintf("第 %d 行格式错误或超过 500 条", n)}
		}
		moq, _ := strconv.Atoi(row[3])
		list = append(list, models.Product{SKU: row[0], Name: row[1], Model: row[2], MOQ: moq, Units: strings.ReplaceAll(row[4], "|", "\n"), Specs: strings.ReplaceAll(row[5], "|", "\n"), Description: row[6], Origin: row[7], Terms: row[8], LeadTime: row[9], Status: "draft", CatalogData: models.CatalogData{EnglishName: row[10], EnglishDescription: row[11]}})
	}
	if len(list) == 0 {
		return nil, validation.Errors{"csv": "请填写至少一条产品"}
	}
	return list, nil
}
func ProductRow(p models.Product) []string {
	return []string{p.SKU, p.Name, p.Model, strconv.Itoa(p.MOQ), strings.ReplaceAll(p.Units, "\n", "|"), strings.ReplaceAll(p.Specs, "\n", "|"), p.Description, p.Origin, p.Terms, p.LeadTime, p.EnglishName, p.EnglishDescription}
}
