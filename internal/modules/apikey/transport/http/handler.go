package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
	"github.com/yi-nology/octopus-v2/internal/kernel/pagination"
	apikeyapp "github.com/yi-nology/octopus-v2/internal/modules/apikey/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
)

type Handler struct {
	app *apikeyapp.App
}

func New(a *apikeyapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/apikeys", h.list)
	r.POST("/api/v1/apikeys", h.create)
	r.PATCH("/api/v1/apikeys/:id", h.update)
	r.DELETE("/api/v1/apikeys/:id", h.delete)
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
	Name            string `json:"name"`
	RateLimitPerMin int    `json:"rate_limit_per_min"`
}

func (h *Handler) create(ctx context.Context, c *app.RequestContext) {
	var req createRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, raw, err := h.app.Create(ctx, apikeyapp.CreateCommand{
		OwnerID: auth.From(c).UserID, Name: req.Name, RateLimitPerMin: req.RateLimitPerMin,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, map[string]any{"key": dto, "secret": raw})
}

type updateRequest struct {
	Name            string `json:"name"`
	RateLimitPerMin *int   `json:"rate_limit_per_min"`
	Enabled         *bool  `json:"enabled"`
}

func (h *Handler) update(ctx context.Context, c *app.RequestContext) {
	var req updateRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	id := auth.From(c)
	dto, err := h.app.Update(ctx, apikeyapp.UpdateCommand{
		OwnerID: ownerFor(id), PublicID: c.Param("id"),
		Name: req.Name, RateLimitPerMin: req.RateLimitPerMin, Enabled: req.Enabled,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) delete(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	if err := h.app.Delete(ctx, ownerFor(id), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, nil)
}

func ownerFor(id auth.Identity) string {
	if id.IsAdmin {
		return ""
	}
	return id.UserID
}

func queryInt(c *app.RequestContext, key string, fallback int) int {
	raw := c.Query(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}
