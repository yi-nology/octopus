package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	inboxapp "github.com/yi-nology/octopus/internal/modules/inbox/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

type Handler struct {
	app *inboxapp.App
}

func New(a *inboxapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/inbox", h.list)
	r.POST("/api/v1/inbox/read", h.read)
	r.GET("/api/v1/inbox/unread_count", h.unreadCount)
	r.GET("/api/v1/digests", h.listDigests)
	r.POST("/api/v1/digests", h.createDigest)
	r.GET("/api/v1/digests/:id", h.getDigest)
	r.PATCH("/api/v1/digests/:id", h.updateDigest)
	r.DELETE("/api/v1/digests/:id", h.deleteDigest)
}

func (h *Handler) list(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	res, err := h.app.List(ctx, id.UserID,
		c.Query("unread_only") == "true", c.Query("source"), c.Query("priority"), page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, res)
}

type readRequest struct {
	IDs []string `json:"ids"`
	All bool     `json:"all"`
}

func (h *Handler) read(ctx context.Context, c *app.RequestContext) {
	var req readRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	n, err := h.app.Read(ctx, auth.From(c).UserID, req.IDs, req.All)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]int64{"read": n})
}

func (h *Handler) unreadCount(ctx context.Context, c *app.RequestContext) {
	n, err := h.app.UnreadCount(ctx, auth.From(c).UserID)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]int64{"count": n})
}

type digestRequest struct {
	Name        string `json:"name"`
	ChannelID   string `json:"channel_id"`
	TemplateID  string `json:"template_id"`
	WindowHours int    `json:"window_hours"`
	Enabled     *bool  `json:"enabled"`
}

func (h *Handler) createDigest(ctx context.Context, c *app.RequestContext) {
	var req digestRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.CreateDigest(ctx, inboxapp.UpsertDigestCommand{
		OwnerID: auth.From(c).UserID, Name: req.Name, ChannelID: req.ChannelID,
		TemplateID: req.TemplateID, WindowHours: req.WindowHours, Enabled: req.Enabled,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, dto)
}

func (h *Handler) updateDigest(ctx context.Context, c *app.RequestContext) {
	var req updateDigestRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.UpdateDigest(ctx, ownerFor(c), inboxapp.UpdateDigestCommand{
		PublicID: c.Param("id"), Name: req.Name, ChannelID: req.ChannelID,
		TemplateID: req.TemplateID, WindowHours: req.WindowHours, Enabled: req.Enabled,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

type updateDigestRequest struct {
	Name        *string `json:"name"`
	ChannelID   *string `json:"channel_id"`
	TemplateID  *string `json:"template_id"`
	WindowHours *int    `json:"window_hours"`
	Enabled     *bool   `json:"enabled"`
}

func (h *Handler) listDigests(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	res, err := h.app.ListDigests(ctx, id.UserID, id.IsAdmin, page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, res)
}

func (h *Handler) getDigest(ctx context.Context, c *app.RequestContext) {
	dto, err := h.app.GetDigest(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) deleteDigest(ctx context.Context, c *app.RequestContext) {
	if err := h.app.DeleteDigest(ctx, ownerFor(c), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, nil)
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
