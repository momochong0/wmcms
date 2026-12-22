package commands

import (
	"context"
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/database"
	"github.com/momochong0/wmcms/services"
)

func init() {
	Register(&Command{Name: "db:backup", Usage: "db:backup", Summary: "创建并校验数据库快照", Run: func(ctx context.Context, base string, args []string) int {
		if len(args) != 0 {
			errf("备份无需参数")
			return 1
		}
		env, err := openApp(base)
		if err != nil {
			errf("加载应用失败: %v", err)
			return 1
		}
		defer env.close()
		path, err := webman.MustResolve[*services.Backups]().Create(ctx)
		if err != nil {
			errf("备份失败: %v", err)
			return 1
		}
		outf("已创建数据库快照 %s", path)
		return 0
	}})
	Register(&Command{Name: "db:restore", Usage: "db:restore --from FILE --to NEW_FILE", Summary: "校验快照后恢复至新文件", Run: func(ctx context.Context, base string, args []string) int {
		fs := newFlagSet("db:restore")
		from := fs.String("from", "", "备份路径")
		to := fs.String("to", "", "新数据库路径")
		if ok, code := parseFlags(fs, args); !ok {
			return code
		}
		if *from == "" || *to == "" || fs.NArg() != 0 {
			errf("请指定 --from 和 --to")
			return 1
		}
		if err := services.RestoreSnapshot(ctx, database.ResolvePath(base, *from), database.ResolvePath(base, *to)); err != nil {
			errf("恢复失败: %v", err)
			return 1
		}
		outf("已恢复到 %s，当前数据库未切换", *to)
		return 0
	}})
}
