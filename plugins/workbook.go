package plugins

import (
	"bytes"
	"encoding/csv"
	"github.com/momochong0/wmcms/validation"
	"github.com/xuri/excelize/v2"
	"strings"
)

// 工作簿沿用 CSV 的列定义和预览流程，SKU 等一律以文本写入。
func Workbook(rows [][]string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range rows {
		for j, v := range row {
			cell, e := excelize.CoordinatesToCellName(j+1, i+1)
			if e != nil {
				return nil, e
			}
			if e = f.SetCellStr("Sheet1", cell, v); e != nil {
				return nil, e
			}
		}
	}
	b, e := f.WriteToBuffer()
	if e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
func WorkbookCSV(b []byte) (string, error) {
	bad := validation.Errors{"file": "请上传有效的 XLSX，首表最多 500 条产品，12 列，解压后不超过 16 MB"}
	f, e := excelize.OpenReader(bytes.NewReader(b), excelize.Options{UnzipSizeLimit: 16 << 20, UnzipXMLSizeLimit: 4 << 20})
	if e != nil {
		return "", bad
	}
	defer f.Close()
	names := f.GetSheetList()
	if len(names) == 0 {
		return "", bad
	}
	rows, e := f.Rows(names[0])
	if e != nil {
		return "", bad
	}
	defer rows.Close()
	var out strings.Builder
	w := csv.NewWriter(&out)
	n := 0
	for rows.Next() {
		n++
		row, e := rows.Columns()
		if e != nil || len(row) > 12 || n > 501 || out.Len() > 2<<20 {
			return "", bad
		}
		if len(row) == 0 {
			continue
		}
		for len(row) < 12 {
			row = append(row, "")
		}
		if e = w.Write(row); e != nil {
			return "", e
		}
	}
	w.Flush()
	if rows.Error() != nil || w.Error() != nil {
		return "", bad
	}
	return out.String(), nil
}
