package commands

import (
	"context"
	"errors"
	"strings"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func init() {
	Register(&Command{
		Name:    "user:create",
		Usage:   "user:create --email EMAIL [--password PASS] [--name NAME] [--role ROLE]",
		Summary: "创建后台用户（密码为空时随机生成并打印）",
		Run:     runUserCreate,
	})
	Register(&Command{
		Name:    "user:password",
		Usage:   "user:password --email EMAIL [--password PASS]",
		Summary: "重置指定邮箱用户的密码（密码为空时随机生成并打印）",
		Run:     runUserPassword,
	})
}

func runUserCreate(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("user:create")
	email := fs.String("email", "", "邮箱（必填）")
	password := fs.String("password", "", "密码（至少 8 位；为空则随机生成）")
	name := fs.String("name", "", "姓名（默认取邮箱 @ 前的部分）")
	role := fs.String("role", models.RoleEditor, "角色 admin、editor 或 sales")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	em := strings.ToLower(strings.TrimSpace(*email))
	if em == "" {
		errf("用法: wmcms user:create --email EMAIL [--password PASS] [--name NAME] [--role ROLE]")
		return 2
	}
	nm := strings.TrimSpace(*name)
	if nm == "" {
		nm = em
		if at := strings.Index(nm, "@"); at > 0 {
			nm = nm[:at]
		}
	}
	pw := *password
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

	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	auth, err := webman.Resolve[*services.Auth]()
	if err != nil {
		errf("解析认证服务失败: %v", err)
		return 1
	}
	user, err := auth.CreateUser(ctx, nm, em, pw, strings.TrimSpace(*role))
	if err != nil {
		var verrs services.ValidationErrors
		if errors.As(err, &verrs) {
			errf("创建用户失败: %s", verrs.Error())
		} else {
			errf("创建用户失败: %v", err)
		}
		return 1
	}
	outf("✓ 已创建用户 #%d：%s <%s>（%s）", user.ID, user.Name, user.Email, models.RoleLabel(user.Role))
	if generated {
		outf("  随机密码：%s", pw)
	}
	return 0
}

func runUserPassword(ctx context.Context, base string, args []string) int {
	fs := newFlagSet("user:password")
	email := fs.String("email", "", "邮箱（必填）")
	password := fs.String("password", "", "新密码（至少 8 位；为空则随机生成）")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	em := strings.ToLower(strings.TrimSpace(*email))
	if em == "" {
		errf("用法: wmcms user:password --email EMAIL [--password PASS]")
		return 2
	}
	pw := *password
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

	env, err := openApp(base)
	if err != nil {
		errf("加载应用失败: %v", err)
		return 1
	}
	defer env.close()

	auth, err := webman.Resolve[*services.Auth]()
	if err != nil {
		errf("解析认证服务失败: %v", err)
		return 1
	}
	if err := auth.SetPasswordByEmail(ctx, em, pw); err != nil {
		if errors.Is(err, services.ErrNotFound) {
			errf("用户不存在: %s", em)
			return 1
		}
		var verrs services.ValidationErrors
		if errors.As(err, &verrs) {
			errf("重置密码失败: %s", verrs.Error())
		} else {
			errf("重置密码失败: %v", err)
		}
		return 1
	}
	if u, err := auth.FindByEmail(ctx, em); err == nil {
		if sessions, e := webman.Resolve[*services.Sessions](); e == nil {
			if _, e := sessions.RevokeByUser(ctx, u.ID, ""); e != nil {
				errf("警告: 重置密码后撤销登录会话失败: %v", e)
			}
		}
		if remember, e := webman.Resolve[*services.Remember](); e == nil {
			if _, e := remember.RevokeByUser(ctx, u.ID); e != nil {
				errf("警告: 重置密码后撤销记住我令牌失败: %v", e)
			}
		}
	}
	outf("✓ 已重置 %s 的密码", em)
	if generated {
		outf("  新密码：%s", pw)
	}
	return 0
}
