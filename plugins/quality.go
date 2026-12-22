package plugins

import (
	"github.com/momochong0/wmcms/models"
	"strings"
)

// 检查已发布产品的实际页面标题，并单独列出未配置的 SEO 覆盖项。
type Finding struct {
	Revision               int
	ID                     int64
	Name, SEO, Translation string
	Percent                int
}

func Review(products []models.Product) []Finding {
	seen := map[string]int{}
	key := func(name, override string) string {
		if strings.TrimSpace(override) != "" {
			name = override
		}
		return strings.ToLower(strings.TrimSpace(name))
	}
	for _, p := range products {
		seen["zh/"+key(p.Name, p.Details.Title)]++
		if p.EnglishName != "" {
			seen["en/"+key(p.EnglishName, p.Details.EnTitle)]++
		}
	}
	var out []Finding
	for _, p := range products {
		var seo, missing []string
		total := 0
		for _, a := range [][3]string{{"名称", p.Name, p.EnglishName}, {"介绍", p.Description, p.EnglishDescription}, {"交期", p.LeadTime, p.EnglishLead}, {"产地", p.Origin, p.EnglishOrigin}, {"条款", p.Terms, p.EnglishTerms}, {"参数", p.Parameters, p.Details.EnParams}, {"SEO 标题", p.Details.Title, p.Details.EnTitle}, {"SEO 描述", p.Details.Description, p.Details.EnDescription}} {
			if strings.TrimSpace(a[1]) != "" {
				total++
				if strings.TrimSpace(a[2]) == "" {
					missing = append(missing, a[0])
				}
			}
		}
		if seen["zh/"+key(p.Name, p.Details.Title)] > 1 {
			seo = append(seo, "中文标题重复")
		}
		if p.EnglishName != "" && seen["en/"+key(p.EnglishName, p.Details.EnTitle)] > 1 {
			seo = append(seo, "英文标题重复")
		}
		if p.Details.Description == "" && p.Description == "" {
			seo = append(seo, "缺中文描述")
		}
		if p.EnglishName != "" && p.Details.EnDescription == "" && p.EnglishDescription == "" {
			seo = append(seo, "缺英文描述")
		}
		if len(p.Images) == 0 {
			seo = append(seo, "缺主图")
		}
		pct := 100
		if total > 0 {
			pct = 100 * (total - len(missing)) / total
		}
		out = append(out, Finding{p.Revision, p.ID, p.Name, strings.Join(seo, "、"), strings.Join(missing, "、"), pct})
	}
	return out
}
