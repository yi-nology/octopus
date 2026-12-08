package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/yi-nology/octopus-v2/internal/kernel/errors"
	"github.com/yi-nology/octopus-v2/internal/kernel/pagination"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/port"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
)

type Handler struct {
	app     *channelapp.App
	catalog port.BotCatalog
}

func New(a *channelapp.App, catalog port.BotCatalog) *Handler {
	return &Handler{app: a, catalog: catalog}
}

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/bots", h.listBots)
	r.POST("/api/v1/channels", h.createChannel)
	r.GET("/api/v1/channels", h.listChannels)
	r.GET("/api/v1/channels/:id", h.getChannel)
	r.PATCH("/api/v1/channels/:id", h.updateChannel)
	r.DELETE("/api/v1/channels/:id", h.archiveChannel)
	r.POST("/api/v1/channels/:id/test", h.testChannel)
}

type createChannelRequest struct {
	Name   string         `json:"name"`
	Type   string         `json:"type"`
	Config map[string]any `json:"config"`
}

type updateChannelRequest struct {
	Name   string         `json:"name"`
	Config map[string]any `json:"config"`
}

func (h *Handler) listBots(ctx context.Context, c *app.RequestContext) {
	httpserver.OK(c, h.catalog.List())
}

func (h *Handler) createChannel(ctx context.Context, c *app.RequestContext) {
	var req createChannelRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: auth.From(c).UserID, Name: req.Name, Type: req.Type, Config: req.Config,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, dto)
}

func (h *Handler) listChannels(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	result, err := h.app.ListChannels(ctx, id.UserID, id.IsAdmin, c.Query("type"), c.Query("status"), page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, result)
}

func (h *Handler) getChannel(ctx context.Context, c *app.RequestContext) {
	dto, err := h.app.GetChannel(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) updateChannel(ctx context.Context, c *app.RequestContext) {
	var req updateChannelRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.UpdateChannel(ctx, channelapp.UpdateChannelCommand{
		OwnerID: ownerFor(c), PublicID: c.Param("id"), Name: req.Name, Config: req.Config,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) archiveChannel(ctx context.Context, c *app.RequestContext) {
	if err := h.app.ArchiveChannel(ctx, ownerFor(c), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, nil)
}

func (h *Handler) testChannel(ctx context.Context, c *app.RequestContext) {
	if err := h.app.TestChannel(ctx, ownerFor(c), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]bool{"valid": true})
}

func ownerFor(c *app.RequestContext) string {
	id := auth.From(c)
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
