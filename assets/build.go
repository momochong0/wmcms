package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 默认目录与 URL 前缀；可通过 config/frontend.yaml 覆盖。
const (
	DefaultSourceDir    = "resources/public/static"
	DefaultOutputDir    = "resources/public/static/build"
	DefaultManifestPath = "resources/public/static/build/manifest.json"
	DefaultBaseURL      = "/static/build"
	DefaultFallbackURL  = "/static"
)

// BuildOptions 控制资源清单构建：扫描 SourceDir 下的文件，写入带内容哈希的副本，
// 并生成兼容 Vite 字段的 ManifestPath。
type BuildOptions struct {
	BasePath     string
	SourceDir    string
	OutputDir    string
	ManifestPath string
}

// BuildResult 是构建结果摘要。
type BuildResult struct {
	Manifest     Manifest
	ManifestPath string
	OutputDir    string
	Files        []string
	// Version 是写入清单内容的短哈希，可直接用作 Inertia 资源版本。
	Version string
}

// Build 执行零 Node 依赖的静态资源构建：对每个文件计算内容哈希、复制到输出目录并写入清单。
func Build(opts BuildOptions) (BuildResult, error) {
	var res BuildResult
	base := opts.BasePath
	sourceDir := resolvePath(base, defaultString(opts.SourceDir, DefaultSourceDir))
	outputDir := resolvePath(base, defaultString(opts.OutputDir, DefaultOutputDir))
	manifestPath := resolvePath(base, defaultString(opts.ManifestPath, DefaultManifestPath))
	if sourceDir == "" || outputDir == "" || manifestPath == "" {
		return res, errors.New("assets: 资源目录与清单路径不能为空")
	}
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return res, fmt.Errorf("解析资源源目录失败: %w", err)
	}
	absOutput, err := filepath.Abs(outputDir)
	if err != nil {
		return res, fmt.Errorf("解析资源输出目录失败: %w", err)
	}
	absBase, _ := filepath.Abs(base)

	// 先读取旧清单，便于构建后清理已不再引用的旧哈希文件。
	oldManifest, _, _ := readManifest(manifestPath)
	manifest := Manifest{}
	fileList := make([]string, 0)

	walkErr := filepath.WalkDir(absSource, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if sameDir(p, absOutput) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absSource, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:5])
		ext := filepath.Ext(rel)
		dir := filepath.Dir(rel)
		name := strings.TrimSuffix(filepath.Base(rel), ext) + "-" + hash + ext
		outRel := name
		if dir != "." {
			outRel = filepath.Join(dir, name)
		}
		outFull := filepath.Join(absOutput, outRel)
		if err := os.MkdirAll(filepath.Dir(outFull), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(outFull, data, 0o644); err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if absBase != "" {
			if baseRel, rerr := filepath.Rel(absBase, p); rerr == nil && baseRel != ".." && !strings.HasPrefix(baseRel, ".."+string(filepath.Separator)) {
				key = filepath.ToSlash(baseRel)
			}
		}
		outSlash := filepath.ToSlash(outRel)
		manifest[key] = Entry{File: outSlash, Src: key, IsEntry: true}
		fileList = append(fileList, outSlash)
		return nil
	})
	if walkErr != nil {
		return res, fmt.Errorf("扫描前端资源目录失败: %w", walkErr)
	}
	if len(manifest) == 0 {
		return res, fmt.Errorf("assets: 资源目录 %s 中没有可构建的文件", absSource)
	}

	// 清理上一次清单中已失效的输出文件。
	newFiles := map[string]bool{}
	for _, e := range manifest {
		newFiles[e.File] = true
	}
	for _, e := range oldManifest {
		file, ok := safeRelative(e.File)
		if !ok || newFiles[file] {
			continue
		}
		_ = os.Remove(filepath.Join(absOutput, filepath.FromSlash(file)))
	}

	// 清单本身位于输出目录时不作为资源条目；随后写入格式化 JSON。
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		return res, fmt.Errorf("创建资源清单目录失败: %w", err)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return res, fmt.Errorf("序列化资源清单失败: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		return res, fmt.Errorf("写入资源清单失败: %w", err)
	}
	sort.Strings(fileList)
	res.Manifest = manifest
	res.ManifestPath = manifestPath
	res.OutputDir = outputDir
	res.Files = fileList
	res.Version = manifestHash(raw)
	return res, nil
}

func defaultString(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}
