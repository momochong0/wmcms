package commands

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/assets"
)

func init() {
	Register(&Command{
		Name:    "assets:build",
		Usage:   "assets:build [--source DIR] [--output DIR] [--manifest FILE]",
		Summary: "构建前端静态资源：生成内容哈希文件与兼容 Vite 的 manifest.json",
		Run:     runAssetsBuild,
	})
}

func runAssetsBuild(_ context.Context, base string, args []string) int {
	fs := newFlagSet("assets:build")
	source := fs.String("source", "", "资源源目录（默认取 config/frontend.yaml 的 source_dir）")
	output := fs.String("output", "", "输出目录（默认取 output_dir）")
	manifest := fs.String("manifest", "", "清单文件路径（默认取 manifest）")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	cfg, err := webman.LoadConfig(filepath.Join(base, "config"))
	if err != nil {
		errf("加载配置失败: %v", err)
		return 1
	}
	sourceDir := strings.TrimSpace(*source)
	if sourceDir == "" {
		sourceDir = cfg.String("frontend.source_dir", assets.DefaultSourceDir)
	}
	outputDir := strings.TrimSpace(*output)
	if outputDir == "" {
		outputDir = cfg.String("frontend.output_dir", assets.DefaultOutputDir)
	}
	manifestPath := strings.TrimSpace(*manifest)
	if manifestPath == "" {
		manifestPath = cfg.String("frontend.manifest", assets.DefaultManifestPath)
	}

	res, err := assets.Build(assets.BuildOptions{
		BasePath:     base,
		SourceDir:    sourceDir,
		OutputDir:    outputDir,
		ManifestPath: manifestPath,
	})
	if err != nil {
		errf("构建前端资源失败: %v", err)
		return 1
	}
	outf("已构建 %d 个前端资源 → %s", len(res.Files), res.OutputDir)
	outf("资源清单：%s（版本 %s）", res.ManifestPath, res.Version)
	return 0
}
