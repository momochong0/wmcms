// Package resources 内嵌 wmcms 的默认模板与静态资源，并在首次运行时释放到 resources/ 目录。
// 仓库中同时保留 resources/views 与 resources/public 作为可编辑的源文件，便于开发与覆盖。
package resources

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed views public
var embedded embed.FS

// Ensure 把内嵌的默认模板与静态资源写入 basePath/resources 下。
// 已存在的文件不会被覆盖（保留用户修改），缺失的文件会自动补齐。
func Ensure(basePath string) error {
	return fs.WalkDir(embedded, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(basePath, "resources", filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if _, statErr := os.Stat(target); statErr == nil {
			return nil
		}
		data, err := embedded.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
