package admin

import (
	"net/http"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/models"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) renderProfile(c *webman.Context, status int, user *models.User, errs map[string]string) error {
	if errs == nil {
		errs = map[string]string{}
	}
	return h.render.Admin(c, status, "profile", render.Data{
		"PageTitle": "个人资料",
		"ActiveNav": "profile",
		"User":      user,
		"Errors":    errs,
		"HasErrors": len(errs) > 0,
	})
}

// ProfileIndex 显示当前登录用户的信息与修改密码表单。
func (h *Handler) ProfileIndex(c *webman.Context) error {
	return h.renderProfile(c, http.StatusOK, h.currentUser(c), nil)
}

// ProfilePassword 校验当前密码后更新登录密码。
func (h *Handler) ProfilePassword(c *webman.Context) error {
	ctx := c.Request.Context()
	user := h.currentUser(c)
	if user == nil {
		return webman.Unauthorized("请先登录")
	}
	current := c.Post("current_password")
	password := c.Post("password")
	confirm := c.Post("password_confirm")

	errs := services.ValidationErrors{}
	if password != "" && password != confirm {
		errs.Add("password_confirm", "两次输入的新密码不一致")
	}
	if errs.HasErrors() {
		return h.renderProfile(c, http.StatusUnprocessableEntity, user, fieldErrors(errs))
	}
	if err := h.auth.ChangePassword(ctx, user.ID, current, password); err != nil {
		if verrs, ok := validationErrors(err); ok {
			return h.renderProfile(c, http.StatusUnprocessableEntity, user, fieldErrors(verrs))
		}
		return err
	}
	h.logInfo("用户 #%d %s 修改了密码", user.ID, user.Email)
	return h.flash(c, "/admin/profile", middleware.FlashSuccess, "密码已更新")
}
