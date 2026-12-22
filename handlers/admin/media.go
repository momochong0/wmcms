package admin

import (
	"errors"
	"fmt"
	"github.com/momochong0/wmcms/plugins"
	"net/http"

	"github.com/momochong0/webmango/go/webman"

	"github.com/momochong0/wmcms/handlers/render"
	"github.com/momochong0/wmcms/middleware"
	"github.com/momochong0/wmcms/services"
)

func (h *Handler) renderMedia(c *webman.Context, status int, errs map[string]string) error {
	list, err := h.media.List(c.Request.Context())
	if err != nil {
		return err
	}
	if errs == nil {
		errs = map[string]string{}
	}
	return h.render.Admin(c, status, "media", render.Data{
		"PageTitle": "媒体库",
		"ActiveNav": "media",
		"MediaList": list,
		"Errors":    errs,
		"HasErrors": len(errs) > 0,
		"MaxMB":     h.media.MaxMB(),
	})
}

// MediaIndex 显示媒体库与上传表单。
func (h *Handler) MediaIndex(c *webman.Context) error {
	return h.renderMedia(c, http.StatusOK, nil)
}

// MediaUpload 处理图片上传：仅接受 JPG/PNG/GIF/WebP，由服务端嗅探内容并随机命名。
func (h *Handler) MediaUpload(c *webman.Context) error {
	ctx := c.Request.Context()
	fh, err := c.UploadFile("file")
	if err != nil {
		h.logWarn("媒体上传失败（表单解析）: %v", err)
		return h.renderMedia(c, http.StatusUnprocessableEntity, map[string]string{
			"file": "请选择要上传的图片文件（表单必须使用 multipart/form-data 编码）",
		})
	}
	var uploadedBy int64
	if u := h.currentUser(c); u != nil {
		uploadedBy = u.ID
	}
	if plugins.Active(c, "images") && c.Request.MultipartForm != nil && len(c.Request.MultipartForm.File["file"]) > 1 {
		files := c.Request.MultipartForm.File["file"]
		if len(files) > 20 {
			return h.renderMedia(c, 422, map[string]string{"file": "一次最多 20 张"})
		}
		for i, file := range files {
			m, e := h.media.Store(ctx, file, uploadedBy)
			if e != nil {
				if _, ok := validationErrors(e); ok {
					return h.renderMedia(c, 422, map[string]string{"file": fmt.Sprintf("已保存前 %d 张，第 %d 张上传失败，请检查格式和大小", i, i+1)})
				}
				return e
			}
			h.recordAudit(c, h.currentUser(c), "media.upload", "批量上传图片", "media", &m.ID)
		}
		return h.flash(c, "/admin/media", middleware.FlashSuccess, fmt.Sprintf("已上传 %d 张图片", len(files)))
	}
	m, err := h.media.Store(ctx, fh, uploadedBy)
	if err != nil {
		if verrs, ok := validationErrors(err); ok {
			return h.renderMedia(c, http.StatusUnprocessableEntity, fieldErrors(verrs))
		}
		return err
	}
	subjectID := m.ID
	h.recordAudit(c, h.currentUser(c), "media.upload", "上传媒体「"+m.OriginalName+"」", "media", &subjectID)
	h.logInfo("后台上传媒体 #%d %s（原名 %s，%d 字节）", m.ID, m.Filename, m.OriginalName, m.Size)
	return h.flash(c, "/admin/media", middleware.FlashSuccess, fmt.Sprintf("图片「%s」已上传", m.OriginalName))
}

// MediaDestroy 删除媒体记录与磁盘文件。
func (h *Handler) MediaDestroy(c *webman.Context) error {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return webman.NotFound("媒体不存在")
	}
	err := h.media.Delete(c.Request.Context(), id)
	if errors.Is(err, services.ErrNotFound) {
		return h.flash(c, "/admin/media", middleware.FlashError, "媒体不存在或已被删除")
	}
	if err != nil {
		return err
	}
	subjectID := id
	h.recordAudit(c, h.currentUser(c), "media.delete", "删除媒体 #"+itoa(id), "media", &subjectID)
	h.logInfo("后台删除媒体 #%d", id)
	return h.flash(c, "/admin/media", middleware.FlashSuccess, "图片已删除")
}
