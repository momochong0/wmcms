// Package assets 提供前端资源清单解析与静态资源构建。
//
// 清单格式兼容 Vite 的 manifest.json（键为源文件路径，值为 file/src/css/imports 等字段）；
// 未生成清单或清单未命中条目时，解析器会回退到固定静态前缀（默认 /static），
// 因此在开发阶段无需先执行构建即可正常渲染页面。
package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Entry 是清单中的一个资源条目（兼容 Vite manifest 字段）。
type Entry struct {
	File    string   `json:"file"`
	Src     string   `json:"src,omitempty"`
	CSS     []string `json:"css,omitempty"`
	Assets  []string `json:"assets,omitempty"`
	Imports []string `json:"imports,omitempty"`
	IsEntry bool     `json:"isEntry,omitempty"`
}

// Manifest 是「源文件路径 -> 资源条目」映射。
type Manifest map[string]Entry

// Config 是加载资源解析器的配置；相对路径以 BasePath 为根。
type Config struct {
	BasePath     string
	ManifestPath string
	SourceDir    string
	BaseURL      string
	FallbackURL  string
	DevServer    string
}

// Options 是创建解析器时的运行参数。
type Options struct {
	SourceDir   string
	BaseURL     string
	FallbackURL string
	DevServer   string
}

// Resolver 依据资源清单把逻辑资源名解析为可访问 URL。
type Resolver struct {
	manifest    Manifest
	version     string
	sourceDir   string
	baseURL     string
	fallbackURL string
	devServer   string
}

// Load 读取清单并创建解析器。清单不存在时返回回退解析器而不报错，
// 便于源码目录直接运行；只有清单内容非法时才返回错误。
func Load(cfg Config) (*Resolver, error) {
	manifestPath := cfg.ManifestPath
	if manifestPath == "" {
		manifestPath = DefaultManifestPath
	}
	manifestPath = resolvePath(cfg.BasePath, manifestPath)
	manifest, raw, err := readManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	resolver := New(manifest, Options{
		SourceDir:   cfg.SourceDir,
		BaseURL:     cfg.BaseURL,
		FallbackURL: cfg.FallbackURL,
		DevServer:   cfg.DevServer,
	})
	resolver.version = manifestHash(raw)
	return resolver, nil
}

// manifestHash 返回清单内容的短哈希，用作 Inertia 的资源版本。
func manifestHash(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// New 用已解析的清单创建解析器。
func New(manifest Manifest, opts Options) *Resolver {
	if manifest == nil {
		manifest = Manifest{}
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	fallbackURL := strings.TrimRight(strings.TrimSpace(opts.FallbackURL), "/")
	if fallbackURL == "" {
		fallbackURL = DefaultFallbackURL
	}
	sourceDir := strings.Trim(strings.ReplaceAll(strings.TrimSpace(opts.SourceDir), "\\", "/"), "/")
	if sourceDir == "" {
		sourceDir = DefaultSourceDir
	}
	return &Resolver{
		manifest:    manifest,
		sourceDir:   sourceDir,
		baseURL:     baseURL,
		fallbackURL: fallbackURL,
		devServer:   strings.TrimRight(strings.TrimSpace(opts.DevServer), "/"),
	}
}

// Version 返回清单内容哈希；未加载清单时为空串（可用于 Inertia 资源版本）。
func (r *Resolver) Version() string {
	if r == nil {
		return ""
	}
	return r.version
}

// URL 把逻辑资源名（如 "site.css"、"admin.js"）解析为最终 URL。
// 优先级：开发服务器 > 清单条目 > 静态回退前缀。
func (r *Resolver) URL(name string) string {
	if r == nil {
		return DefaultFallbackURL + "/" + path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	}
	name = strings.Trim(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"), "/")
	if name == "" {
		return r.fallbackURL + "/"
	}
	key, entry, ok := r.lookup(name)
	if r.devServer != "" {
		source := path.Join(r.sourceDir, name)
		if ok {
			if entry.Src != "" {
				source = entry.Src
			} else if strings.Contains(key, "/") {
				// 无 src 字段时用清单键（通常是源文件相对路径）定位开发服务器资源。
				source = strings.TrimLeft(strings.ReplaceAll(key, "\\", "/"), "/")
			}
		}
		return joinURL(r.devServer, source)
	}
	if ok {
		if file, valid := safeRelative(entry.File); valid {
			return joinURL(r.baseURL, file)
		}
	}
	return joinURL(r.fallbackURL, path.Base(name))
}

// Styles 返回若干入口关联的样式表 URL（含 Vite imports 引用的样式）。
func (r *Resolver) Styles(names ...string) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	for _, name := range names {
		if r == nil || r.devServer != "" {
			add(r.URL(name))
			continue
		}
		key, entry, ok := r.lookup(strings.TrimSpace(name))
		if !ok {
			add(r.URL(name))
			continue
		}
		r.collectCSS(key, map[string]bool{}, add)
		if len(entry.CSS) == 0 && strings.HasSuffix(strings.ToLower(entry.File), ".css") {
			if file, valid := safeRelative(entry.File); valid {
				add(joinURL(r.baseURL, file))
			}
		}
	}
	return out
}

// Scripts 返回若干入口关联的脚本 URL。
func (r *Resolver) Scripts(names ...string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, name := range names {
		u := r.URL(name)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

func (r *Resolver) collectCSS(key string, visiting map[string]bool, add func(string)) {
	if visiting[key] {
		return
	}
	visiting[key] = true
	entry := r.manifest[key]
	for _, imp := range entry.Imports {
		if _, ok := r.manifest[imp]; ok {
			r.collectCSS(imp, visiting, add)
		}
	}
	for _, css := range entry.CSS {
		if file, valid := safeRelative(css); valid {
			add(joinURL(r.baseURL, file))
		}
	}
}

func (r *Resolver) lookup(name string) (string, Entry, bool) {
	if r == nil || len(r.manifest) == 0 {
		return "", Entry{}, false
	}
	if e, ok := r.manifest[name]; ok {
		return name, e, true
	}
	// 允许按路径后缀匹配：模板只需写逻辑名（如 admin.js），
	// 清单键既可以是 Vite 的 "resources/public/static/admin.js"，也可以是简写。
	keys := make([]string, 0, len(r.manifest))
	for k := range r.manifest {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	suffix := "/" + name
	for _, k := range keys {
		entry := r.manifest[k]
		if strings.HasSuffix(strings.ReplaceAll(k, "\\", "/"), suffix) || entry.Src == name {
			return k, entry, true
		}
	}
	return "", Entry{}, false
}

func readManifest(manifestPath string) (Manifest, []byte, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, nil, nil
		}
		return nil, nil, fmt.Errorf("读取资源清单失败: %w", err)
	}
	manifest := Manifest{}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, nil, fmt.Errorf("解析资源清单 %s 失败: %w", manifestPath, err)
	}
	return manifest, raw, nil
}

func joinURL(base, file string) string {
	file = strings.TrimLeft(strings.ReplaceAll(file, "\\", "/"), "/")
	if file == "" {
		return base
	}
	return strings.TrimRight(base, "/") + "/" + file
}

// safeRelative 拒绝越出资源目录的清单路径，避免把不受控 URL 带入页面。
func safeRelative(p string) (string, bool) {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if p == "" || strings.Contains(p, "://") || strings.HasPrefix(p, "/") {
		return "", false
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

func resolvePath(basePath, p string) string {
	if p == "" || filepath.IsAbs(p) || basePath == "" {
		return p
	}
	return filepath.Join(basePath, filepath.FromSlash(p))
}
