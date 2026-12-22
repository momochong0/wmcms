// Package plugins 在应用启动时装配内置扩展。各进程读取相同的配置，停用时保留业务数据。
package plugins

import "database/sql"
import "strings"
import "github.com/momochong0/webmango/go/webman"

type Extension struct {
	Key, Title, URL string
	Enabled         bool
}
type Registry struct {
	PublicURL    string
	DB           *sql.DB
	Fields       []Field
	Synonyms     string
	GA, GTM, Ads string
	Entries      []Extension
	Enabled      map[string]bool
}

func New(cfg *webman.Config) *Registry {
	r := &Registry{PublicURL: strings.TrimRight(cfg.String("cms.public_url", ""), "/"), Enabled: map[string]bool{}}
	for _, def := range []Extension{
		{"videos", "视频库", "/admin/videos", true}, {"studio", "主站页面设计", "/admin/studio", true}, {"locales", "前台语言词典", "/admin/locales", true}, {"factor", "动态验证码登录", "", false},
		{"assistant", "翻译与 SEO 草稿", "/admin/draft", false},
		{"transfer", "ERP 与企业微信推送", "/admin/inquiries", false},
		{"forms", "自定义询盘字段", "", false},
		{"antispam", "垃圾询盘隔离", "/admin/inquiries?status=spam", false},
		{"search", "搜索联想、同义词和范围", "/products", true},
		{"images", "响应式图片与裁剪", "/admin/media", true},
		{"tracking", "访客授权与广告转化", "", false},
		{"operations", "健康检查与站内告警", "/admin/health", true},
		{"sitebackup", "每日站点快照", "", false},
		{"dispatch", "老客户优先及业务员轮转", "", false},
		{"receipts", "多语言客户回执", "/admin/receipts", false},
		{"quality", "产品 SEO 与翻译检查", "/admin/quality", true},
		{"batch", "产品批量管理", "/admin/batch", true},
		{"documents", "资料与证书下载", "/admin/documents", true},
		{"content", "双语内容与落地页", "/admin/blocks", true},
		{"analytics", "营销分析", "/admin/analytics", true},
		{"crm", "客户档案与工作台", "/admin/customers", true},
		{"quotes", "报价版本", "/admin/inquiries", true},
	} {
		def.Enabled = cfg.Bool("plugins."+def.Key, def.Enabled)
		r.Entries = append(r.Entries, def)
		r.Enabled[def.Key] = def.Enabled
	}
	if r.Enabled["forms"] {
		r.Fields = Fields(cfg.String("plugins.fields", ""))
	}
	r.Synonyms = cfg.String("plugins.synonyms", "")
	if r.Enabled["tracking"] {
		r.GA = cfg.String("plugins.ga", "")
		r.GTM = cfg.String("plugins.gtm", "")
		r.Ads = cfg.String("plugins.ads", "")
	}
	return r
}
func Enabled(key string) bool { return webman.MustResolve[*Registry]().Enabled[key] }
