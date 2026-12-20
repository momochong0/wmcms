package commands

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/database/seeders"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func init() {
	Register(&Command{
		Name:    "install",
		Usage:   "install [--email EMAIL] [--password PASS] [--name NAME] [--role ROLE] [--demo]",
		Summary: "安装应用：执行迁移、创建首个管理员，可选写入示例内容",
		Run:     runInstall,
	})
	Register(&Command{
		Name:    "db:seed",
		Usage:   "db:seed",
		Summary: "写入中文示例内容（幂等，按 slug 跳过已存在记录）",
		Run:     runSeed,
	})
}

func runInstall(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("install")
	email := fs.String("email", "", "管理员邮箱（默认取 ADMIN_EMAIL）")
	password := fs.String("password", "", "管理员密码（默认取 ADMIN_PASSWORD；为空则随机生成）")
	name := fs.String("name", "", "管理员姓名（默认取 ADMIN_NAME）")
	role := fs.String("role", "", "角色 admin 或 editor（默认 admin）")
	demo := fs.Bool("demo", false, "写入示例分类、标签、文章与页面")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	// 1. 迁移
	applied, err := migrateAll(ctx, env.db)
	if err != nil {
		errf("迁移失败: %v", err)
		return 1
	}
	if len(applied) == 0 {
		outf("✓ 数据库已是最新状态")
	} else {
		outf("✓ 已执行 %d 个数据库迁移", len(applied))
	}

	// 2. 无用户时创建首个管理员
	auth, err := webman.Resolve[*services.Auth]()
	if err != nil {
		errf("解析认证服务失败: %v", err)
		return 1
	}
	users, err := auth.CountUsers(ctx)
	if err != nil {
		errf("读取用户数量失败: %v", err)
		return 1
	}
	if users == 0 {
		em := strings.TrimSpace(*email)
		if em == "" {
			em = strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))
		}
		if em == "" {
			em = "admin@example.com"
		}
		pw := *password
		if pw == "" {
			pw = os.Getenv("ADMIN_PASSWORD")
		}
		generated := false
		if pw == "" {
			rnd, err := generatePassword()
			if err != nil {
				errf("%v", err)
				return 1
			}
			pw = rnd
			generated = true
		}
		nm := strings.TrimSpace(*name)
		if nm == "" {
			nm = strings.TrimSpace(os.Getenv("ADMIN_NAME"))
		}
		if nm == "" {
			nm = "管理员"
		}
		rl := strings.TrimSpace(*role)
		if rl == "" {
			rl = models.RoleAdmin
		}
		user, err := auth.CreateUser(ctx, nm, em, pw, rl)
		if err != nil {
			var verrs services.ValidationErrors
			if errors.As(err, &verrs) {
				errf("创建管理员失败: %s", verrs.Error())
			} else {
				errf("创建管理员失败: %v", err)
			}
			return 1
		}
		outf("✓ 已创建管理员：%s <%s>（%s）", user.Name, user.Email, models.RoleLabel(user.Role))
		if generated {
			outf("")
			outf("  初始密码（仅本次显示，请妥善保存）：%s", pw)
			outf("")
		}
	} else {
		outf("✓ 已存在 %d 个用户，跳过创建管理员（如需新增用户请运行 wmcms user:create）", users)
	}

	// 3. 可选示例数据
	if *demo {
		sum, err := seeders.Demo(ctx, env.db)
		if err != nil {
			errf("写入示例数据失败: %v", err)
			return 1
		}
		outf("✓ 示例数据：新增分类 %d、标签 %d、文章 %d、页面 %d（跳过已存在文章 %d 篇）",
			sum.Categories, sum.Tags, sum.Articles, sum.Pages, sum.SkippedArticles)
	}

	outf("")
	outf("安装完成。运行 `wmcms start` 启动服务，后台入口：/admin")
	return 0
}

func runSeed(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("db:seed")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	sum, err := seeders.Demo(ctx, env.db)
	if err != nil {
		errf("写入示例数据失败: %v", err)
		return 1
	}
	outf("已写入示例数据：分类 %d、标签 %d、文章 %d、页面 %d（跳过已存在文章 %d 篇）",
		sum.Categories, sum.Tags, sum.Articles, sum.Pages, sum.SkippedArticles)
	if sum.Articles == 0 && sum.Categories == 0 && sum.Pages == 0 && sum.Tags == 0 {
		outf("提示：示例内容已存在，无需重复写入")
	}
	return 0
}
