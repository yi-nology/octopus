package app

import (
	"bytes"
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"text/template"
	"time"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/template/domain"
	"github.com/yi-nology/octopus/internal/modules/template/port"
)

type CreateTemplateCommand struct {
	OwnerID     string
	Name        string
	Description string
	Content     string
	Variables   []string
}

type UpdateTemplateCommand struct {
	OwnerID  string
	PublicID string
	Name     string
	// Description 指针语义：nil = 保持原值，非 nil（含空串）= 覆盖。
	// 前端发布/取消发布只 PATCH visibility，不能把描述擦掉。
	Description *string
	Content     string
	Variables   []string
	// Visibility 可选：非空时同步发布/取消发布（public/private）。
	Visibility string
}

type TemplateDTO struct {
	ID          string    `json:"id"`
	OwnerID     string    `json:"owner_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Content     string    `json:"content"`
	Variables   []string  `json:"variables"`
	Status      string    `json:"status"`
	Visibility  string    `json:"visibility"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type App struct {
	repo  port.Repository
	ids   id.Generator
	clock clock.Clock
}

func New(repo port.Repository, ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, ids: ids, clock: clk}
}

func (a *App) CreateTemplate(ctx context.Context, cmd CreateTemplateCommand) (*TemplateDTO, error) {
	now := a.clock.Now()
	tpl, err := domain.NewTemplate(a.ids.New(), cmd.OwnerID, cmd.Name, cmd.Description, cmd.Content, cmd.Variables, now)
	if err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	if err := a.repo.Create(ctx, tpl); err != nil {
		return nil, err
	}
	return toTemplateDTO(tpl), nil
}

func (a *App) UpdateTemplate(ctx context.Context, cmd UpdateTemplateCommand) (*TemplateDTO, error) {
	tpl, err := a.repo.GetByPublicID(ctx, cmd.OwnerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	name := cmd.Name
	if name == "" {
		name = tpl.Name
	}
	desc := tpl.Description
	if cmd.Description != nil {
		desc = *cmd.Description
	}
	content := cmd.Content
	if content == "" {
		content = tpl.Content
	}
	vars := cmd.Variables
	if vars == nil {
		vars = tpl.Variables
	}
	if err := tpl.Update(name, desc, content, vars, a.clock.Now()); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	if cmd.Visibility != "" {
		if err := tpl.SetVisibility(domain.Visibility(cmd.Visibility), a.clock.Now()); err != nil {
			return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
		}
	}
	if err := a.repo.Update(ctx, tpl); err != nil {
		return nil, err
	}
	return toTemplateDTO(tpl), nil
}

func (a *App) GetTemplate(ctx context.Context, ownerID, publicID string) (*TemplateDTO, error) {
	tpl, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	return toTemplateDTO(tpl), nil
}

func (a *App) ListTemplates(ctx context.Context, ownerID string, all bool, status string, page pagination.Page) (pagination.Result[TemplateDTO], error) {
	rows, total, err := a.repo.List(ctx, port.ListFilter{
		OwnerID: ownerID, All: all, Status: status, Page: page.Page, PageSize: page.Size,
	})
	if err != nil {
		return pagination.Result[TemplateDTO]{}, err
	}
	items := make([]TemplateDTO, 0, len(rows))
	for _, tpl := range rows {
		items = append(items, *toTemplateDTO(tpl))
	}
	return pagination.Result[TemplateDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) ArchiveTemplate(ctx context.Context, ownerID, publicID string) error {
	return a.repo.Archive(ctx, ownerID, publicID)
}

func (a *App) RenderByID(ctx context.Context, ownerID, publicID string, vars map[string]any) (string, error) {
	tpl, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return "", err
	}
	if tpl.Status != domain.StatusEnabled {
		return "", kerrors.New(kerrors.CodeTemplateRenderFailed, "template is not enabled")
	}
	for _, name := range tpl.Variables {
		if _, ok := vars[name]; !ok {
			return "", kerrors.Wrap(kerrors.CodeTemplateRenderFailed, "missing template variable "+name, nil)
		}
	}
	return renderContent(tpl.Content, vars)
}

// PreviewCommand 模板预览（不落库、不投递）。
type PreviewCommand struct {
	Content string
	Values  map[string]any
}

// Preview 渲染给定内容供管理台实时预览；语法/缺变量错误原样透出（400）。
// 渲染器是纯 text/template（无 FuncMap、missingkey=error），任意登录用户可安全调用。
func (a *App) Preview(ctx context.Context, cmd PreviewCommand) (string, error) {
	if strings.TrimSpace(cmd.Content) == "" {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "content is required")
	}
	return a.RenderText(ctx, cmd.Content, cmd.Values)
}

// ExportTemplate 导出模板（含 content/variables；模板市场/备份用）。
// 导入即现有 CreateTemplate（校验 + 重名 409），前端负责文件选择与回填。
func (a *App) ExportTemplate(ctx context.Context, ownerID, publicID string) (*TemplateDTO, error) {
	tpl, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	return toTemplateDTO(tpl), nil
}

// ListMarket 模板市场：全员已发布（visibility=public）且启用中的模板，含 content 供预览/导入。
func (a *App) ListMarket(ctx context.Context, page pagination.Page) (pagination.Result[TemplateDTO], error) {
	rows, total, err := a.repo.List(ctx, port.ListFilter{
		All: true, Status: string(domain.StatusEnabled),
		Visibility: string(domain.VisibilityPublic),
		Page:       page.Page, PageSize: page.Size,
	})
	if err != nil {
		return pagination.Result[TemplateDTO]{}, err
	}
	items := make([]TemplateDTO, 0, len(rows))
	for _, tpl := range rows {
		items = append(items, *toTemplateDTO(tpl))
	}
	return pagination.Result[TemplateDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

// ImportFromMarket 把市场模板复制到自己名下（重名自动加序号后缀）。
// 私有模板不可被他人导入（不泄露存在性，统一 404）。
func (a *App) ImportFromMarket(ctx context.Context, ownerID, sourcePublicID string) (*TemplateDTO, error) {
	src, err := a.repo.GetByPublicID(ctx, "", sourcePublicID)
	if err != nil {
		return nil, err
	}
	if src.Visibility != domain.VisibilityPublic && src.OwnerID != ownerID {
		return nil, domain.ErrNotFound
	}
	name := src.Name
	// 依次尝试原名、 (2)… (10)；i=10 尝试 (10) 后放弃
	for i := 1; i <= 10; i++ {
		dto, err := a.CreateTemplate(ctx, CreateTemplateCommand{
			OwnerID: ownerID, Name: name, Description: src.Description,
			Content: src.Content, Variables: src.Variables,
		})
		if err == nil {
			return dto, nil
		}
		if !stderrors.Is(err, domain.ErrNameConflict) {
			return nil, err
		}
		name = fmt.Sprintf("%s (%d)", src.Name, i+1)
	}
	return nil, domain.ErrNameConflict
}

// RenderText 直接渲染给定模板文本（无 owner scope、无变量声明校验），
// 供 ingress 默认模板等平台侧内容使用。
func (a *App) RenderText(_ context.Context, content string, vars map[string]any) (string, error) {
	return renderContent(content, vars)
}

func renderContent(content string, vars map[string]any) (string, error) {
	tt, err := template.New("template").Option("missingkey=error").Parse(content)
	if err != nil {
		return "", kerrors.Wrap(kerrors.CodeTemplateRenderFailed, err.Error(), err)
	}
	var buf bytes.Buffer
	if err := tt.Execute(&buf, vars); err != nil {
		return "", kerrors.Wrap(kerrors.CodeTemplateRenderFailed, err.Error(), err)
	}
	return buf.String(), nil
}

func toTemplateDTO(tpl *domain.Template) *TemplateDTO {
	vars := append([]string(nil), tpl.Variables...)
	vis := tpl.Visibility
	if vis == "" {
		vis = domain.VisibilityPrivate
	}
	return &TemplateDTO{
		ID: tpl.PublicID, OwnerID: tpl.OwnerID, Name: tpl.Name, Description: tpl.Description,
		Content: tpl.Content, Variables: vars, Status: string(tpl.Status),
		Visibility: string(vis), Version: tpl.Version,
		CreatedAt: tpl.CreatedAt, UpdatedAt: tpl.UpdatedAt,
	}
}

var _ port.Renderer = (*App)(nil)
