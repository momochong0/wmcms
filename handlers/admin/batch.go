package admin

import (
	"bytes"
	"encoding/csv"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/plugins"
	"github.com/momochong0/wmcms/services"
	"io"
	"strings"
)

func csvFile(c *webman.Context, name string, rows [][]string) error {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	for _, row := range rows {
		for i, v := range row {
			if t := strings.TrimSpace(v); t != "" && strings.ContainsAny(t[:1], "=+-@") {
				row[i] = "'" + v
			}
		}
		if e := w.Write(row); e != nil {
			return e
		}
	}
	w.Flush()
	if e := w.Error(); e != nil {
		return e
	}
	c.WithHeader("Content-Disposition", "attachment; filename="+name+".csv")
	c.WithHeader("Cache-Control", "private, no-store")
	return c.Blob(200, "text/csv; charset=utf-8", b.Bytes())
}
func (h *Handler) Batch(c *webman.Context) error {
	ctx := c.Request.Context()
	if c.Request.Method == "GET" && c.Query("export") == "1" {
		rows := [][]string{strings.Split(plugins.ProductHeader, ",")}
		for page := 1; ; page++ {
			items, n, e := h.products.List(ctx, false, page)
			if e != nil {
				return e
			}
			for _, p := range items {
				rows = append(rows, plugins.ProductRow(p))
			}
			if page*12 >= n {
				break
			}
		}
		h.recordAudit(c, nil, "products.export", "导出产品", "product", nil)
		if c.Query("format") == "xlsx" {
			b, e := plugins.Workbook(rows)
			if e != nil {
				return e
			}
			c.WithHeader("Content-Disposition", "attachment; filename=products.xlsx")
			c.WithHeader("Cache-Control", "private, no-store")
			return c.Blob(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
		}
		return csvFile(c, "products", rows)
	}
	d := render.Data{"Data": plugins.ProductHeader + "\n", "IDs": c.Post("ids")}
	var e error
	if c.Request.Method == "POST" {
		act := c.Post("action")
		if act == "preview" || act == "import" {
			raw := c.Post("data")
			if fh, err := c.UploadFile("file"); act == "preview" && err == nil && fh != nil {
				f, err := fh.Open()
				if err != nil {
					return err
				}
				defer f.Close()
				b, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
				if err != nil {
					return err
				}
				raw = string(b)
				if len(b) <= 2<<20 && strings.HasSuffix(strings.ToLower(fh.Filename), ".xlsx") {
					raw, e = plugins.WorkbookCSV(b)
					if e != nil {
						return h.extensionPage(c, "batch", "产品批量管理", d, e)
					}
				}
			}
			if len(raw) > 2<<20 {
				e = services.ValidationErrors{"data": "导入文件及转换后 CSV 上限 2 MB"}
			} else {
				d["Data"] = raw
				list, err := plugins.ParseProducts(raw)
				e = err
				if e == nil {
					e = h.products.Import(ctx, list, act == "preview")
				}
				if e == nil && act == "preview" {
					d["Preview"] = len(list)
					d["PageTitle"] = "批量预览"
					return h.render.Admin(c, 200, "batch", d)
				}
			}
		} else {
			e = h.products.BatchStatus(ctx, c.Post("ids"), act)
		}
	}
	return h.extensionPage(c, "batch", "产品批量管理", d, e)
}
