package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
	"github.com/yi-nology/octopus-v2/internal/kernel/pagination"
	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	"github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
)

type Handler struct {
	app *agentapp.App
}

func New(a *agentapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.GET("/api/v1/agent/sessions", h.list)
	r.GET("/api/v1/agent/sessions/:id", h.get)
	r.POST("/api/v1/agent/sessions/:id/confirm", h.confirm)
}

func (h *Handler) list(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	result, err := h.app.List(ctx, id.UserID, id.IsAdmin, c.Query("state"), c.Query("priority"), c.Query("agent"), page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, result)
}

func (h *Handler) get(ctx context.Context, c *app.RequestContext) {
	dto, err := h.app.Get(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

type confirmRequest struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func (h *Handler) confirm(ctx context.Context, c *app.RequestContext) {
	var req confirmRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	id := auth.From(c)
	reply, err := h.app.Confirm(ctx, ownerFor(c), c.Param("id"),
		domain.ConfirmAction(req.Action), req.Reason, displayOperator(id))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]string{"reply": reply})
}

func ownerFor(c *app.RequestContext) string {
	id := auth.From(c)
	if id.IsAdmin {
		return ""
	}
	return id.UserID
}

func displayOperator(id auth.Identity) string {
	if id.Username != "" {
		return id.Username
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
