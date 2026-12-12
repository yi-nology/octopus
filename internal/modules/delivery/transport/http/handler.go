package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	deliveryapp "github.com/yi-nology/octopus/internal/modules/delivery/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

type Handler struct {
	app *deliveryapp.App
}

func New(a *deliveryapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.POST("/api/v1/sends", h.enqueue)
	r.POST("/api/v1/sends/quick", h.enqueueQuick)
	r.GET("/api/v1/sends", h.list)
	r.GET("/api/v1/sends/:id", h.get)
}

type enqueueRequest struct {
	ChannelID      string         `json:"channel_id"`
	TemplateID     string         `json:"template_id"`
	Variables      map[string]any `json:"variables"`
	IdempotencyKey string         `json:"idempotency_key"`
	MediaID        string         `json:"media_id"`
}

func (h *Handler) enqueue(ctx context.Context, c *app.RequestContext) {
	var req enqueueRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.Enqueue(ctx, deliveryapp.EnqueueCommand{
		OwnerID: auth.From(c).UserID, ChannelID: req.ChannelID, TemplateID: req.TemplateID,
		Variables: req.Variables, IdempotencyKey: req.IdempotencyKey, MediaID: req.MediaID,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Accepted(c, dto)
}

type quickRequest struct {
	ChannelID string `json:"channel_id"`
	Content   string `json:"content"`
	MediaID   string `json:"media_id"`
}

func (h *Handler) enqueueQuick(ctx context.Context, c *app.RequestContext) {
	var req quickRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.QuickEnqueueMedia(ctx, auth.From(c).UserID, req.ChannelID, req.Content, req.MediaID)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Accepted(c, dto)
}

func (h *Handler) list(ctx context.Context, c *app.RequestContext) {
	p, sz := paginationPage(c)
	result, err := h.app.ListJobs(ctx, ownerFor(c), c.Query("status"), kernelPagination(p, sz))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, result)
}

func (h *Handler) get(ctx context.Context, c *app.RequestContext) {
	detail, err := h.app.Get(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, detail)
}

func ownerFor(c *app.RequestContext) string {
	id := auth.From(c)
	if id.IsAdmin {
		return ""
	}
	return id.UserID
}

func kernelPagination(p, sz int) pagination.Page {
	return pagination.New(p, sz)
}

func paginationPage(c *app.RequestContext) (page, size int) {
	page, size = 1, 20
	if v, err := strconv.Atoi(c.Query("page")); err == nil && v > 0 {
		page = v
	}
	if v, err := strconv.Atoi(c.Query("page_size")); err == nil && v > 0 && v <= 200 {
		size = v
	}
	return page, size
}
