package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

type IngestFilter struct {
	OwnerID  string
	All      bool
	Status   string
	Page     int
	PageSize int
}

type IngestRepository interface {
	Create(ctx context.Context, i *domain.Ingest) error
	Update(ctx context.Context, i *domain.Ingest) error
	GetByID(ctx context.Context, id uint64) (*domain.Ingest, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Ingest, error)
	GetByToken(ctx context.Context, token string) (*domain.Ingest, error)
	List(ctx context.Context, f IngestFilter) ([]*domain.Ingest, int64, error)
	Archive(ctx context.Context, ownerID, publicID string) error
}

type TicketFilter struct {
	OwnerID  string
	All      bool
	Status   string
	Source   string
	IngestID uint64
	Page     int
	PageSize int
}

type TicketRepository interface {
	Create(ctx context.Context, t *domain.Ticket) error
	Update(ctx context.Context, t *domain.Ticket) error
	GetByID(ctx context.Context, id uint64) (*domain.Ticket, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Ticket, error)
	FindByFingerprint(ctx context.Context, ingestID uint64, fp string) (*domain.Ticket, error)
	List(ctx context.Context, f TicketFilter) ([]*domain.Ticket, int64, error)
	IncrementSuppressed(ctx context.Context, id uint64) error
	Resolve(ctx context.Context, id uint64, now time.Time) error
	EscalateDue(ctx context.Context, before time.Time, now time.Time, limit int) ([]*domain.Ticket, error)
	MarkEscalated(ctx context.Context, id uint64, now time.Time) error
}

// SourceParser 单个 source 载荷解析器（由 adapter/source 实现）。
type SourceParser interface {
	Parse(raw []byte) (domain.Event, error)
}

// SourceRegistry 按 source 名取解析器。
type SourceRegistry interface {
	Get(source string) (SourceParser, bool)
}

// Renderer 模板渲染（template app 适配）。
type Renderer interface {
	RenderByID(ctx context.Context, ownerID, publicID string, vars map[string]any) (string, error)
	RenderText(ctx context.Context, content string, vars map[string]any) (string, error)
}

// Deliverer 出站投递（delivery app 适配，内容直发）。
type Deliverer interface {
	QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error
}

// OwnershipChecker 保存期归属校验（channel/template app 适配）。
type OwnershipChecker interface {
	ValidateChannel(ctx context.Context, ownerID, publicID string) error
	ValidateTemplate(ctx context.Context, ownerID, publicID string) error
}

// SessionHook agent 会话钩子（agent app 实现）：source=agent 且 session_id 非空的事件
// 在渲染后、投递前调用；返回追加提示行后的内容与会话 public id。
type SessionHook interface {
	PrepareAgentNotification(ctx context.Context, ownerID string, rule *domain.Rule,
		ev domain.Event, content string, now time.Time) (string, string, error)
}

// SubscriberResolver 订阅人 → 通道集合解析（subscriber app 实现）。
// 未知/停用订阅人由实现侧静默跳过；urgent 无视免打扰由实现侧判断。
type SubscriberResolver interface {
	Resolve(ctx context.Context, subscriberUIDs []string, source, priority string, now time.Time) []string
}

// InboxRecorder 站内收件箱写入钩子（inbox app 实现）：每条实际投递的事件落一条。
type InboxRecorder interface {
	Record(ctx context.Context, ownerID string, ev domain.Event, content string, now time.Time)
}
