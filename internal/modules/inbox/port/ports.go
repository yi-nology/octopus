package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus-v2/internal/modules/inbox/domain"
)

type ItemFilter struct {
	OwnerID    string
	UnreadOnly bool
	Source     string
	Priority   string
	Page       int
	PageSize   int
}

type ItemRepository interface {
	Create(ctx context.Context, i *domain.Item) error
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Item, error)
	List(ctx context.Context, f ItemFilter) ([]*domain.Item, int64, error)
	UnreadCount(ctx context.Context, ownerID string) (int64, error)
	Read(ctx context.Context, ownerID string, publicIDs []string, all bool, now time.Time) (int64, error)
	Undigested(ctx context.Context, ownerID string, cutoff time.Time, limit int) ([]*domain.Item, error)
	MarkDigested(ctx context.Context, ownerID string, ids []uint64, now time.Time) error
}

type DigestConfigRepository interface {
	Create(ctx context.Context, c *domain.DigestConfig) error
	Update(ctx context.Context, c *domain.DigestConfig) error
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.DigestConfig, error)
	List(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.DigestConfig, int64, error)
	Delete(ctx context.Context, ownerID, publicID string) error
	DueConfigs(ctx context.Context, now time.Time, limit int) ([]*domain.DigestConfig, error)
	MarkRun(ctx context.Context, id uint64, now time.Time) error
}

// Deliverer digest 出站（delivery app 适配）。
type Deliverer interface {
	QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error
}
