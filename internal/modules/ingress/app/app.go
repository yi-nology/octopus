package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/modules/ingress/port"
)

type CreateIngestCommand struct {
	OwnerID string
	Name    string
	Source  string
	Config  domain.Config
}

type UpdateIngestCommand struct {
	OwnerID  string
	PublicID string
	Name     string
	Config   domain.Config
}

type IngestDTO struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Source      string        `json:"source"`
	Status      string        `json:"status"`
	TokenMasked string        `json:"token"`
	Endpoint    string        `json:"endpoint"`
	Config      domain.Config `json:"config"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

type App struct {
	ingests     port.IngestRepository
	tickets     port.TicketRepository
	sources     port.SourceRegistry
	renderer    port.Renderer
	deliver     port.Deliverer
	checker     port.OwnershipChecker
	sessions    port.SessionHook
	subscribers port.SubscriberResolver
	inbox       port.InboxRecorder
	ids         id.Generator
	clock       clock.Clock
}

func New(ingests port.IngestRepository, tickets port.TicketRepository, sources port.SourceRegistry,
	renderer port.Renderer, deliver port.Deliverer, checker port.OwnershipChecker,
	ids id.Generator, clk clock.Clock) *App {
	return &App{
		ingests: ingests, tickets: tickets, sources: sources, renderer: renderer,
		deliver: deliver, checker: checker, ids: ids, clock: clk,
	}
}

// WithSessionHook 挂载 agent 会话钩子（agent 模块装配时调用）。
func (a *App) WithSessionHook(h port.SessionHook) *App {
	a.sessions = h
	return a
}

// WithSubscriberResolver 挂载订阅偏好解析（subscriber 模块装配时调用）。
func (a *App) WithSubscriberResolver(r port.SubscriberResolver) *App {
	a.subscribers = r
	return a
}

// WithInboxRecorder 挂载站内收件箱写入（inbox 模块装配时调用）。
func (a *App) WithInboxRecorder(r port.InboxRecorder) *App {
	a.inbox = r
	return a
}

func (a *App) CreateIngest(ctx context.Context, cmd CreateIngestCommand) (*IngestDTO, string, error) {
	if err := domain.ValidateConfig(cmd.Config); err != nil {
		return nil, "", err
	}
	if err := a.validateRefs(ctx, cmd.OwnerID, cmd.Config); err != nil {
		return nil, "", kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	token, err := newIngestToken()
	if err != nil {
		return nil, "", kerrors.Wrap(kerrors.CodeInternal, "generate ingest token", err)
	}
	now := a.clock.Now()
	ing, err := domain.NewIngest(a.ids.New(), cmd.OwnerID, cmd.Name, cmd.Source, token, cmd.Config, now)
	if err != nil {
		return nil, "", kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	if err := a.ingests.Create(ctx, ing); err != nil {
		return nil, "", err
	}
	return toDTO(ing), token, nil
}

func (a *App) UpdateIngest(ctx context.Context, cmd UpdateIngestCommand) (*IngestDTO, error) {
	if err := domain.ValidateConfig(cmd.Config); err != nil {
		return nil, err
	}
	if err := a.validateRefs(ctx, cmd.OwnerID, cmd.Config); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	ing, err := a.ingests.GetByPublicID(ctx, cmd.OwnerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	name := cmd.Name
	if name == "" {
		name = ing.Name
	}
	if err := ing.Update(name, cmd.Config, a.clock.Now()); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	if err := a.ingests.Update(ctx, ing); err != nil {
		return nil, err
	}
	return toDTO(ing), nil
}

func (a *App) GetIngest(ctx context.Context, ownerID, publicID string) (*IngestDTO, error) {
	ing, err := a.ingests.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	return toDTO(ing), nil
}

func (a *App) ListIngests(ctx context.Context, ownerID string, all bool, status string, page pagination.Page) (pagination.Result[IngestDTO], error) {
	rows, total, err := a.ingests.List(ctx, port.IngestFilter{
		OwnerID: ownerID, All: all, Status: status, Page: page.Page, PageSize: page.Size,
	})
	if err != nil {
		return pagination.Result[IngestDTO]{}, err
	}
	items := make([]IngestDTO, 0, len(rows))
	for _, ing := range rows {
		items = append(items, *toDTO(ing))
	}
	return pagination.Result[IngestDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) ArchiveIngest(ctx context.Context, ownerID, publicID string) error {
	return a.ingests.Archive(ctx, ownerID, publicID)
}

// newIngestToken 生成接入凭证：crypto/rand 24 字节 hex（192-bit 熵）。
// 不能用 ULID——它是时间可预测的（48-bit 时间戳 + 80-bit 随机），
// 作为免鉴权 URL 凭证弱于同仓其他凭证（apikey/callback 均为 crypto/rand）。
func newIngestToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// IngestByToken ack 轮询等免身份端点按 token 定位接入端点。
// 与 HandleIngest 同口径：仅启用态可用（停用/归档 token 失效），
// 且 agent ack 只接受 source=agent 的接入端点凭证（其他接入 token 不能读取会话确认）。
func (a *App) IngestByToken(ctx context.Context, token string) (*domain.Ingest, error) {
	ing, err := a.loadIngest(ctx, token)
	if err != nil {
		return nil, err
	}
	if ing.Source != "agent" {
		return nil, domain.ErrNotFound
	}
	return ing, nil
}

// RotateToken 轮换接入凭证；返回新明文 token（仅本次可见完整值）。
func (a *App) RotateToken(ctx context.Context, ownerID, publicID string) (string, error) {
	ing, err := a.ingests.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return "", err
	}
	newToken, err := newIngestToken()
	if err != nil {
		return "", kerrors.Wrap(kerrors.CodeInternal, "generate ingest token", err)
	}
	if err := ing.RotateToken(newToken, a.clock.Now()); err != nil {
		return "", err
	}
	if err := a.ingests.Update(ctx, ing); err != nil {
		return "", err
	}
	return newToken, nil
}

// validateRefs 保存期归属校验：默认目标、动作/升级通道、各级模板引用。
func (a *App) validateRefs(ctx context.Context, ownerID string, cfg domain.Config) error {
	for _, ch := range cfg.Targets {
		if err := a.checker.ValidateChannel(ctx, ownerID, ch); err != nil {
			return err
		}
	}
	if cfg.DefaultTemplateID != "" {
		if err := a.checker.ValidateTemplate(ctx, ownerID, cfg.DefaultTemplateID); err != nil {
			return err
		}
	}
	for _, r := range cfg.Rules {
		for _, act := range r.Actions {
			for _, ch := range act.Channels {
				if err := a.checker.ValidateChannel(ctx, ownerID, ch); err != nil {
					return err
				}
			}
			if act.TemplateID != "" {
				if err := a.checker.ValidateTemplate(ctx, ownerID, act.TemplateID); err != nil {
					return err
				}
			}
		}
		if r.Escalate != nil {
			for _, ch := range r.Escalate.Channels {
				if err := a.checker.ValidateChannel(ctx, ownerID, ch); err != nil {
					return err
				}
			}
			if r.Escalate.TemplateID != "" {
				if err := a.checker.ValidateTemplate(ctx, ownerID, r.Escalate.TemplateID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func toDTO(ing *domain.Ingest) *IngestDTO {
	return &IngestDTO{
		ID: ing.PublicID, Name: ing.Name, Source: ing.Source, Status: string(ing.Status),
		TokenMasked: maskToken(ing.Token), Endpoint: ing.EndpointPath(), Config: ing.Config,
		CreatedAt: ing.CreatedAt, UpdatedAt: ing.UpdatedAt,
	}
}

// maskToken 列表/详情只回显首尾各 4 位；完整 token 仅创建/轮换响应与 endpoint 给出。
func maskToken(token string) string {
	if len(token) <= 8 {
		return "****"
	}
	return token[:4] + "…" + token[len(token)-4:]
}
