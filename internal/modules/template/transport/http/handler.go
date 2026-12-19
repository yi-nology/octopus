package http

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	templateapp "github.com/yi-nology/octopus/internal/modules/template/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

type Handler struct {
	app *templateapp.App
}

func New(a *templateapp.App) *Handler { return &Handler{app: a} }

func (h *Handler) Register(r *server.Hertz) {
	r.POST("/api/v1/templates", h.create)
	r.GET("/api/v1/templates", h.list)
	r.GET("/api/v1/templates/:id", h.get)
	r.PATCH("/api/v1/templates/:id", h.update)
	r.DELETE("/api/v1/templates/:id", h.archive)
	r.GET("/api/v1/templates/:id/export", h.exportTpl)
	r.POST("/api/v1/templates/preview", h.preview)
	r.POST("/api/v1/templates/import", h.importMarket)
}

// exportTpl 模板导出：回完整对象（含 content/variables），前端下载为 JSON。
func (h *Handler) exportTpl(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	owner := id.UserID
	if id.IsAdmin {
		owner = ""
	}
	dto, err := h.app.ExportTemplate(ctx, owner, c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="template-`+dto.ID+`.json"`)
	httpserver.OK(c, map[string]any{"template": dto})
}

type previewRequest struct {
	Content string         `json:"content"`
	Values  map[string]any `json:"values"`
}

// preview 模板实时预览：渲染但不落库、不投递。
func (h *Handler) preview(ctx context.Context, c *app.RequestContext) {
	var req previewRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	out, err := h.app.Preview(ctx, templateapp.PreviewCommand{Content: req.Content, Values: req.Values})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, map[string]string{"rendered": out})
}

type writeRequest struct {
	Name string `json:"name"`
	// Description 指针语义：PATCH 省略 = 保持，显式空串 = 清空（发布按钮只发 visibility 不擦描述）
	Description *string  `json:"description"`
	Content     string   `json:"content"`
	Variables   []string `json:"variables"`
	// Visibility 可选（public/private）：PATCH 时同步发布/取消发布。
	Visibility string `json:"visibility"`
}

func (h *Handler) create(ctx context.Context, c *app.RequestContext) {
	var req writeRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	desc := ""
	if req.Description != nil {
		desc = *req.Description
	}
	dto, err := h.app.CreateTemplate(ctx, templateapp.CreateTemplateCommand{
		OwnerID: auth.From(c).UserID, Name: req.Name, Description: desc,
		Content: req.Content, Variables: req.Variables,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, dto)
}

func (h *Handler) list(ctx context.Context, c *app.RequestContext) {
	id := auth.From(c)
	page := pagination.New(queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	// scope=market：模板市场（全员已发布模板），不按 owner 过滤
	if c.Query("scope") == "market" {
		result, err := h.app.ListMarket(ctx, page)
		if err != nil {
			httpserver.Fail(c, err)
			return
		}
		httpserver.OK(c, result)
		return
	}
	result, err := h.app.ListTemplates(ctx, id.UserID, id.IsAdmin, c.Query("status"), page)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, result)
}

type importRequest struct {
	TemplateID string `json:"template_id"`
}

// importMarket 从模板市场导入（复制到自己名下，重名自动加序号）。
func (h *Handler) importMarket(ctx context.Context, c *app.RequestContext) {
	var req importRequest
	if err := c.BindJSON(&req); err != nil || req.TemplateID == "" {
		httpserver.Fail(c, kerrors.New(kerrors.CodeInvalidArgument, "template_id is required"))
		return
	}
	dto, err := h.app.ImportFromMarket(ctx, auth.From(c).UserID, req.TemplateID)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Created(c, dto)
}

func (h *Handler) get(ctx context.Context, c *app.RequestContext) {
	dto, err := h.app.GetTemplate(ctx, ownerFor(c), c.Param("id"))
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) update(ctx context.Context, c *app.RequestContext) {
	var req writeRequest
	if err := c.BindJSON(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	dto, err := h.app.UpdateTemplate(ctx, templateapp.UpdateTemplateCommand{
		OwnerID: ownerFor(c), PublicID: c.Param("id"), Name: req.Name, Description: req.Description,
		Content: req.Content, Variables: req.Variables, Visibility: req.Visibility,
	})
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.OK(c, dto)
}

func (h *Handler) archive(ctx context.Context, c *app.RequestContext) {
	if err := h.app.ArchiveTemplate(ctx, ownerFor(c), c.Param("id")); err != nil {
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
