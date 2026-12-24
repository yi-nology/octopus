package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	subscriberapp "github.com/yi-nology/octopus/internal/modules/subscriber/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

type Handler struct {
	app *subscriberapp.App
}

func New(a *subscriberapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/subscribers", h.list)
	r.POST("/api/v1/subscribers", h.upsert)
	r.PATCH("/api/v1/subscribers/:uid", h.upsertExisting)
	r.DELETE("/api/v1/subscribers/:uid", h.delete)
}

type writeRequest struct {
	Channels      []string `json:"channels"`
	Sources       []string `json:"sources"`
	QuietStartMin int      `json:"quiet_start_min"`
	QuietEndMin   int      `json:"quiet_end_min"`
	Enabled       *bool    `json:"enabled"`
}

// patchRequest PATCH 语义：未出现的字段为 nil，不得覆盖原值。
type patchRequest struct {
	Channels      *[]string `json:"channels"`
	Sources       *[]string `json:"sources"`
	QuietStartMin *int      `json:"quiet_start_min"`
	QuietEndMin   *int      `json:"quiet_end_min"`
	Enabled       *bool     `json:"enabled"`
}

func (h *Handler) upsert(ctx context.Context, c *app.RequestContext) {
	var req writeRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	id := auth.From(c)
	dto, err := h.app.Upsert(ctx, subscriberapp.UpsertCommand{
		CallerUID: id.UserID, CallerAdmin: id.IsAdmin,
		Channels: req.Channels, Sources: req.Sources,
		QuietStartMin: req.QuietStartMin, QuietEndMin: req.QuietEndMin, Enabled: req.Enabled,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) upsertExisting(ctx context.Context, c *app.RequestContext) {
	var req patchRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	id := auth.From(c)
	dto, err := h.app.Update(ctx, subscriberapp.UpdateCommand{
		CallerUID: id.UserID, CallerAdmin: id.IsAdmin, TargetUID: c.Param("uid"),
		Channels: req.Channels, Sources: req.Sources,
		QuietStartMin: req.QuietStartMin, QuietEndMin: req.QuietEndMin, Enabled: req.Enabled,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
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

func (h *Handler) delete(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	if err := h.app.Delete(ctx, id.UserID, id.IsAdmin, c.Param("uid")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, nil)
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
