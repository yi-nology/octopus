// Package http 集成方使用面（/api/v1/ext/*）：X-API-Key 凭证，
// 身份注入为 key 归属人后复用 delivery/agent 的应用服务。
package http

import (
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	hertzserver "github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
	apikeymiddleware "github.com/yi-nology/octopus-v2/internal/modules/apikey/transport/middleware"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
)

type QuickSender interface {
	QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) (*deliveryapp.JobDTO, error)
}

type AckLookup interface {
	LookupAck(ctx context.Context, ownerID, sessionID string,
	) (found bool, acked bool, action, by, reason string, at *ackTime, err error)
}

type ackTime = time.Time

type Handler struct {
	sender QuickSender
	ack    AckLookup
	mw     *apikeymiddleware.APIKeyAuth
}

func New(sender QuickSender, ack AckLookup, mw *apikeymiddleware.APIKeyAuth) *Handler {
	return &Handler{sender: sender, ack: ack, mw: mw}
}

func (h *Handler) Register(r *hertzserver.Hertz) {
	r.POST("/api/v1/ext/send/quick", h.mw.Middleware(), h.quickSend)
	r.GET("/api/v1/ext/agent/ack", h.mw.Middleware(), h.agentAck)
}

type quickRequest struct {
	ChannelID string `json:"channel_id"`
	Content   string `json:"content"`
}

func (h *Handler) quickSend(ctx context.Context, c *app.RequestContext) {
	var req quickRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.sender.QuickEnqueue(ctx, auth.From(c).UserID, req.ChannelID, req.Content)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Accepted(c, dto)
}

func (h *Handler) agentAck(ctx context.Context, c *app.RequestContext) {
	if h.ack == nil {
		httpserver.Fail(c, kerrors.New(kerrors.CodeInternal, "agent ack not configured"))
		return
	}
	sessionID := c.Query("session_id")
	if sessionID == "" {
		httpserver.Fail(c, kerrors.New(kerrors.CodeInvalidArgument, "session_id is required"))
		return
	}
	found, acked, action, by, reason, at, err := h.ack.LookupAck(ctx, auth.From(c).UserID, sessionID)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	if !found {
		httpserver.Fail(c, kerrors.New(kerrors.CodeNotFound, "session not found"))
		return
	}
	out := map[string]any{"session_id": sessionID, "ack": nil}
	if acked {
		out["ack"] = map[string]any{"action": action, "by": by, "reason": reason, "at": at}
	}
	httpserver.OK(c, out)
}
