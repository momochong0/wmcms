package models

import "strings"

type CatalogEntry struct {
	ID, Parent                  int64
	Kind, Name, English, Fields string
}
type CatalogData struct {
	CategoryID, BrandID, TemplateID                                           int64
	Category, Brand, Gallery, Parameters                                      string
	EnglishName, EnglishDescription, EnglishLead, EnglishOrigin, EnglishTerms string
	Images                                                                    []string
}
type Parameter struct{ Name, Value string }

func (p CatalogData) Attributes() []Parameter {
	var out []Parameter
	for line := range strings.SplitSeq(p.Parameters, "\n") {
		if name, value, ok := strings.Cut(line, "="); ok {
			out = append(out, Parameter{name, value})
		}
	}
	return out
}
func (p *Product) Translate() {
	if p.EnglishName != "" {
		p.Name = p.EnglishName
		p.Description = p.EnglishDescription
		p.LeadTime = p.EnglishLead
		p.Origin = p.EnglishOrigin
		p.Terms = p.EnglishTerms
	}
}
