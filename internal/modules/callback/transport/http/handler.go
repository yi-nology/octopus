package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	callbackapp "github.com/yi-nology/octopus/internal/modules/callback/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

// Handler 出站回调订阅管理面（zeus JWT 身份；非 admin 仅本人）。
type Handler struct {
	app *callbackapp.App
}

func New(a *callbackapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/webhooks", h.list)
	r.POST("/api/v1/webhooks", h.create)
	r.PATCH("/api/v1/webhooks/:id", h.update)
	r.DELETE("/api/v1/webhooks/:id", h.delete)
	r.POST("/api/v1/webhooks/:id/test", h.test)
	r.POST("/api/v1/webhooks/:id/rotate-secret", h.rotateSecret)
}

func ownerID(id auth.Identity) string {
	if id.IsAdmin {
		return "" // admin 全量 scope
	}
	return id.UserID
}

func queryInt(c *app.RequestContext, key string, fallback int) int {
	if v, err := strconv.Atoi(c.Query(key)); err == nil && v > 0 {
		return v
	}
	return fallback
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

type createRequest struct {
	URL           string `json:"url"`
	OnSuccess     bool   `json:"on_success"`
	OnFailure     bool   `json:"on_failure"`
	AllowLoopback bool   `json:"allow_loopback"`
	Secret        string `json:"secret"`
}

func (h *Handler) create(ctx context.Context, c *app.RequestContext) {
	var req createRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, raw, err := h.app.Create(ctx, callbackapp.CreateCommand{
		OwnerID: auth.From(c).UserID, URL: req.URL,
		OnSuccess: req.OnSuccess, OnFailure: req.OnFailure,
		AllowLoopback: req.AllowLoopback, Secret: req.Secret,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, map[string]any{"webhook": dto, "secret": raw})
}

type updateRequest struct {
	URL           *string `json:"url"`
	OnSuccess     *bool   `json:"on_success"`
	OnFailure     *bool   `json:"on_failure"`
	AllowLoopback *bool   `json:"allow_loopback"`
	Enabled       *bool   `json:"enabled"`
	Secret        string  `json:"secret"`
}

func (h *Handler) update(ctx context.Context, c *app.RequestContext) {
	var req updateRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	id := auth.From(c)
	dto, err := h.app.Update(ctx, callbackapp.UpdateCommand{
		OwnerID: ownerID(id), PublicID: c.Param("id"),
		URL: req.URL, OnSuccess: req.OnSuccess, OnFailure: req.OnFailure,
		AllowLoopback: req.AllowLoopback, Enabled: req.Enabled, Secret: req.Secret,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) delete(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	if err := h.app.Delete(ctx, ownerID(id), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]string{"deleted": c.Param("id")})
}

func (h *Handler) test(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	status, err := h.app.Test(ctx, ownerID(id), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]any{"upstream_status": status, "ok": status >= 200 && status < 300})
}

func (h *Handler) rotateSecret(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	secret, err := h.app.RotateSecret(ctx, ownerID(id), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]string{"secret": secret})
}
