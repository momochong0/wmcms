package models

import (
	"strconv"
	"strings"
)

type ProductDetails struct{ Price, Currency, Tiers, Capacity, Port, Payment, Packaging, Sample, OEM, ODM, Custom, Warranty, Certificates, HSCode, Weight, Dimensions, Tags, Slug, Title, Description, EnTitle, EnDescription, EnParams, Variants string }
type Option struct {
	Spec, SKU, Price, Lead, Image string
	MOQ                           int
}

func (p Product) PathKey() string {
	if p.Details.Slug != "" {
		return p.Details.Slug
	}
	return strconv.FormatInt(p.ID, 10)
}
func (p Product) Options() []Option {
	var out []Option
	for _, spec := range p.Specifications() {
		o := Option{Spec: spec, SKU: p.SKU, MOQ: p.MOQ, Price: p.Details.Price, Lead: p.LeadTime}
		for row := range strings.SplitSeq(p.Details.Variants, "\n") {
			v := strings.Split(strings.TrimSpace(row), "|")
			if len(v) >= 5 && v[0] == spec {
				o.SKU = v[1]
				o.MOQ, _ = strconv.Atoi(v[2])
				o.Price = v[3]
				o.Lead = v[4]
				if len(v) == 6 {
					for i, id := range strings.Split(p.Gallery, ",") {
						if id == v[5] && i < len(p.Images) {
							o.Image = p.Images[i]
						}
					}
				}
				break
			}
		}
		out = append(out, o)
	}
	return out
}
func (p Product) Minimum() int {
	opts := p.Options()
	if len(opts) == 0 {
		return p.MOQ
	}
	n := opts[0].MOQ
	for _, v := range opts {
		n = min(n, v.MOQ)
	}
	return n
}

func (p Product) InitialMOQ() int {
	if options := p.Options(); len(options) > 0 {
		return options[0].MOQ
	}
	return p.MOQ
}
