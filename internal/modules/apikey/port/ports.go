package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus-v2/internal/modules/apikey/domain"
)

type Repository interface {
	Create(ctx context.Context, k *domain.APIKey) error
	Update(ctx context.Context, k *domain.APIKey) error
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.APIKey, error)
	FindByHash(ctx context.Context, prefix, keyHash string) (*domain.APIKey, error)
	// FindByPrefix prefix 索引取候选集（app 侧常数时间比对）
	FindByPrefix(ctx context.Context, prefix string) ([]*domain.APIKey, error)
	List(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.APIKey, int64, error)
	Delete(ctx context.Context, ownerID, publicID string) error
	TouchLastUsed(ctx context.Context, publicID string, now time.Time) error
}
