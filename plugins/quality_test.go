package plugins

import (
	"github.com/momochong0/wmcms/models"
	"strings"
	"testing"
)

func TestReview(t *testing.T) {
	p := models.Product{Name: "设备", Description: "设备说明"}
	p.EnglishName = "Tool"
	other := p
	other.EnglishDescription = "Description"
	other.Details.Title = "独立标题"
	other.Details.EnTitle = "Tool"
	out := Review([]models.Product{p, other})
	if len(out) != 2 || out[0].Percent != 50 || out[1].Percent != 100 || !strings.Contains(out[1].SEO, "英文标题重复") || strings.Contains(out[0].SEO, "中文标题重复") {
		t.Fatal(out)
	}
}
