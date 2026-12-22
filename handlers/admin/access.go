package admin

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
	"strings"
)

func (h *Handler) Access(c *webman.Context) error {
	a := webman.MustResolve[*services.Access]()
	ctx := c.Request.Context()
	ps, us, e := a.List(ctx)
	if e != nil {
		return e
	}
	p := services.Policy{Name: c.Post("name"), Base: c.Post("base"), ID: formID(c.Post("policy"))}
	if c.Request.Method == "POST" {
		p.Grants = strings.Join(c.Request.Form["grant"], ",")
		e = a.Save(ctx, p, formID(c.Post("user")))
	}
	return h.extensionPage(c, "access", "角色权限", render.Data{"Policies": ps, "Members": us, "Form": p}, e)
}
