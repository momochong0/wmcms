package admin

import (
	"github.com/momochong0/webmango/go/webman"
	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) Videos(c *webman.Context) error {
	s := webman.MustResolve[*services.Videos]()
	ctx := c.Request.Context()
	list, e := s.List(ctx)
	if e != nil {
		return e
	}
	if c.Request.Method == "POST" {
		if id := formID(c.Post("id")); id > 0 {
			e = s.Publish(ctx, id, c.Post("publish") == "1")
		} else {
			file, _ := c.UploadFile("file")
			e = s.Upload(ctx, c.Post("title"), file)
		}
	}
	return h.extensionPage(c, "videos", "视频库", render.Data{"Items": list, "Title": c.Post("title")}, e)
}
