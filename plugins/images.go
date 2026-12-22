package plugins

import (
	"bytes"
	"errors"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
)

// 原始文件始终保留。只生成固定尺寸，避免对超大图片分配解码内存。
func Resize(path string, width int, square bool) ([]byte, error) {
	if width != 320 && width != 640 && width != 1200 {
		return nil, errors.New("不支持的尺寸")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	cfg, _, e := image.DecodeConfig(f)
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 20000000 {
		return nil, errors.New("图片格式或尺寸不支持")
	}
	if _, e = f.Seek(0, 0); e != nil {
		return nil, e
	}
	src, _, e := image.Decode(f)
	if e != nil {
		return nil, e
	}
	r := src.Bounds()
	if square {
		side := min(r.Dx(), r.Dy())
		x, y := (r.Dx()-side)/2, (r.Dy()-side)/2
		r = image.Rect(x, y, x+side, y+side).Add(r.Min)
	}
	w := min(width, r.Dx())
	h := max(1, w*r.Dy()/r.Dx())
	if h > 4000 {
		return nil, errors.New("长图请使用原图")
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, r, draw.Over, nil)
	var b bytes.Buffer
	e = jpeg.Encode(&b, dst, &jpeg.Options{Quality: 82})
	return b.Bytes(), e
}
