package http

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	mediaapp "github.com/yi-nology/octopus/internal/modules/media/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

// Handler 媒体附件管理面（zeus JWT 身份；非 admin 仅本人）。
type Handler struct {
	app *mediaapp.App
}

func New(a *mediaapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/media", h.list)
	r.POST("/api/v1/media", h.upload)
	r.GET("/api/v1/media/:id", h.download)
	r.DELETE("/api/v1/media/:id", h.delete)
}

func ownerID(id auth.Identity) string {
	if id.IsAdmin {
		return ""
	}
	return id.UserID
}

func queryInt(c *app.RequestContext, key string, fallback int) int {
	if v, err := strconv.Atoi(c.Query(key)); err == nil && v > 0 {
		return v
	}
	return fallback
}

func (h *Handler) upload(ctx context.Context, c *app.RequestContext) {
	fh, err := c.Request.FormFile("file")
	if err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, "multipart field \"file\" is required", err))
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, mediaapp.MaxSize+1))
	if err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.Upload(ctx, auth.From(c).UserID, fh.Filename, fh.Header.Get("Content-Type"), data)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, dto)
}

func (h *Handler) list(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	res, err := h.app.List(ctx, id.UserID, id.IsAdmin, page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, res)
}

// download 附件下载：强制 oct nosniff + attachment（防存储型 XSS：html/svg 不内联渲染）。
func (h *Handler) download(ctx context.Context, c *app.RequestContext) {
	asset, err := h.app.Get(ctx, ownerID(auth.From(c)), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", `attachment; filename="`+sanitizeFilename(asset.Filename)+`"`)
	c.SetContentType(safeContentType(asset.ContentType))
	c.SetStatusCode(http.StatusOK)
	_, _ = c.Write(asset.Data)
}

func (h *Handler) delete(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	if err := h.app.Delete(ctx, ownerID(id), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]string{"deleted": c.Param("id")})
}

func sanitizeFilename(name string) string {
	return strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(name)
}

// safeContentType 统一归一化媒体类型：大小写/参数（如 Text/HTML; charset=utf-8）
// 不能绕过 html/svg 的强制 octet-stream 规则；解析失败同样降级 octet-stream。
func safeContentType(raw string) string {
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil || mt == "" {
		return "application/octet-stream"
	}
	mt = strings.ToLower(mt)
	if mt == "text/html" || mt == "image/svg+xml" {
		return "application/octet-stream"
	}
	return mt
}
