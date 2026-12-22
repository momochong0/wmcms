package commands

import (
	"context"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/services"
)

func init() {
	for _, name := range []string{"site:backup", "site:restore"} {
		usage := "site:backup --to NEW_DIR"
		if name == "site:restore" {
			usage = "site:restore --from DIR --to NEW_DIR"
		}
		Register(&Command{Name: name, Usage: usage, Summary: "离线备份或恢复数据库、媒体、配置和模板到新目录", Run: func(ctx context.Context, base string, args []string) int {
			fs := newFlagSet(name)
			to := fs.String("to", "", "全新目录")
			from := fs.String("from", "", "备份目录")
			if ok, code := parseFlags(fs, args); !ok {
				return code
			}
			if *to == "" || fs.NArg() != 0 || (*from != "") != (name == "site:restore") {
				errf("用法 %s", usage)
				return 1
			}
			dst := database.ResolvePath(base, *to)
			var e error
			if *from != "" {
				e = services.RestoreSite(ctx, database.ResolvePath(base, *from), dst)
			} else {
				env, err := openApp(base)
				if err != nil {
					errf("加载失败 %v", err)
					return 1
				}
				defer env.close()
				e = webman.MustResolve[*services.Backups]().Site(ctx, base, webman.MustResolve[*services.Media]().Dir(), dst)
			}
			if e != nil {
				errf("操作失败 %v", e)
				return 1
			}
			outf("已写入 %s，未切换现有站点", dst)
			return 0
		}})
	}
}
