package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

type IngestFilter struct {
	OwnerID string
	All     bool
	Status  string
	Page    int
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
