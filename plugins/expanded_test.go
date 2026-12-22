package plugins

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTradeWorkbook(t *testing.T) {
	b, e := Workbook([][]string{strings.Split(ProductHeader, ","), {"00009", "电机", "Model", "3", "pcs"}})
	if e != nil {
		t.Fatal(e)
	}
	txt, e := WorkbookCSV(b)
	if e != nil {
		t.Fatal(e)
	}
	items, e := ParseProducts(txt)
	if e != nil || len(items) != 1 || items[0].SKU != "00009" {
		t.Fatal(items, e)
	}
	if _, e = WorkbookCSV([]byte("bad")); e == nil {
		t.Fatal("错误的工作簿未拦截")
	}
}
func TestTradeResize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.png")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 800, 400))); e != nil {
		t.Fatal(e)
	}
	f.Close()
	for _, crop := range []bool{false, true} {
		b, e := Resize(p, 320, crop)
		if e != nil {
			t.Fatal(e)
		}
		cfg, e := jpeg.DecodeConfig(bytes.NewReader(b))
		if e != nil || cfg.Width != 320 || (crop && cfg.Height != 320) || (!crop && cfg.Height != 160) {
			t.Fatal(cfg, e)
		}
	}
}
