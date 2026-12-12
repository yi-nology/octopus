package http

import (
	"context"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	ingressapp "github.com/yi-nology/octopus/internal/modules/ingress/app"
	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/platform/keyedlimiter"
)

// AgentAckLookup agent 会话确认结果的扁平查询（agent app 实现）。
type AgentAckLookup interface {
	LookupAck(ctx context.Context, ownerID, sessionID string,
	) (found bool, acked bool, action, by, reason string, at *timeVal, err error)
}

type timeVal = time.Time

type Handler struct {
	app     *ingressapp.App
	limiter *keyedlimiter.Registry[string]
	ack     AgentAckLookup
}

func New(a *ingressapp.App) *Handler {
	return &Handler{app: a}
}

// WithRateLimiter 挂载按 token 的入站限速（ingest/ack 端点用）。
func (h *Handler) WithRateLimiter(r *keyedlimiter.Registry[string]) *Handler {
	h.limiter = r
	return h
}

// WithAgentAck 挂载 agent 会话确认查询。
func (h *Handler) WithAgentAck(l AgentAckLookup) *Handler {
	h.ack = l
	return h
}

func (h *Handler) Register(r *server.Hertz) {
	r.POST("/api/v1/ingests", h.create)
	r.GET("/api/v1/ingests", h.list)
	r.GET("/api/v1/ingests/:id", h.get)
	r.PATCH("/api/v1/ingests/:id", h.update)
	r.DELETE("/api/v1/ingests/:id", h.archive)
	r.POST("/api/v1/ingests/:id/rotate-token", h.rotateToken)
	r.POST("/api/v1/ingest/:token", h.ingest)
	// 协议方言入口（免身份；独立前缀避免与 :token 参数路由冲突）
	r.POST("/api/v1/ingest-ntfy/:token", h.ingestNtfy)
	r.PUT("/api/v1/ingest-ntfy/:token", h.ingestNtfy)
	r.POST("/api/v1/ingest-slack/:token", h.ingestSlack)
	r.POST("/api/v1/ingest-dingtalk/:token", h.ingestDingtalk)
	r.POST("/api/v1/ingest-wecom/:token", h.ingestWecom)
	r.POST("/api/v1/ingest-feishu/:token", h.ingestFeishu)
	r.GET("/api/v1/ingest/:token/agent/ack", h.agentAck)
	r.GET("/api/v1/tickets", h.listTickets)
	r.GET("/api/v1/tickets/:id", h.getTicket)
	r.POST("/api/v1/tickets/:id/resolve", h.resolveTicket)
}

type ingestWriteRequest struct {
	Name   string        `json:"name"`
	Source string        `json:"source"`
	Config domain.Config `json:"config"`
}

func (h *Handler) create(ctx context.Context, c *app.RequestContext) {
	var req ingestWriteRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, token, err := h.app.CreateIngest(ctx, ingressapp.CreateIngestCommand{
		OwnerID: auth.From(c).UserID, Name: req.Name, Source: req.Source, Config: req.Config,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, map[string]any{"ingest": dto, "token": token})
}

func (h *Handler) list(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	result, err := h.app.ListIngests(ctx, id.UserID, id.IsAdmin, c.Query("status"), page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, result)
}

func (h *Handler) get(ctx context.Context, c *app.RequestContext) {
	dto, err := h.app.GetIngest(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) update(ctx context.Context, c *app.RequestContext) {
	var req ingestWriteRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.UpdateIngest(ctx, ingressapp.UpdateIngestCommand{
		OwnerID: ownerFor(c), PublicID: c.Param("id"), Name: req.Name, Config: req.Config,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) archive(ctx context.Context, c *app.RequestContext) {
	if err := h.app.ArchiveIngest(ctx, ownerFor(c), c.Param("id")); err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, nil)
}

func (h *Handler) rotateToken(ctx context.Context, c *app.RequestContext) {
	token, err := h.app.RotateToken(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]string{"token": token})
}

// ingest 免身份入口：token 即凭证。
func (h *Handler) ingest(ctx context.Context, c *app.RequestContext) {
	token, ok := h.beginIngest(c)
	if !ok {
		return
	}
	body := c.Request.Body()
	res, err := h.app.HandleIngest(ctx, token, c.Query("template_id"), body)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Accepted(c, res)
}

// agentAck agent 侧回传轮询：token 即凭证；404=会话不存在，ack=null=尚未确认。
func (h *Handler) agentAck(ctx context.Context, c *app.RequestContext) {
	if h.ack == nil {
		httpserver.Fail(c, kerrors.New(kerrors.CodeInternal, "agent ack not configured"))
		return
	}
	token := c.Param("token")
	if h.limiter != nil {
		if wait, ok := h.limiter.AllowWithRetryAfter(token, 0); !ok {
			c.Header("Retry-After", strconv.Itoa(wait))
			httpserver.Fail(c, kerrors.New(kerrors.CodeRateLimited, "ack rate limited"))
			return
		}
	}
	ing, err := h.app.IngestByToken(ctx, token)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	sessionID := c.Query("session_id")
	if sessionID == "" {
		httpserver.Fail(c, kerrors.New(kerrors.CodeInvalidArgument, "session_id is required"))
		return
	}
	found, acked, action, by, reason, at, err := h.ack.LookupAck(ctx, ing.OwnerID, sessionID)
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

func (h *Handler) listTickets(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	result, err := h.app.ListTickets(ctx, id.UserID, id.IsAdmin, c.Query("status"), c.Query("source"), c.Query("ingest_id"), page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, result)
}

func (h *Handler) getTicket(ctx context.Context, c *app.RequestContext) {
	dto, err := h.app.GetTicket(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) resolveTicket(ctx context.Context, c *app.RequestContext) {
	if err := h.app.ResolveTicket(ctx, ownerFor(c), c.Param("id")); err != nil {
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
