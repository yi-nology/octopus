package port

import (
	"context"

	"github.com/yi-nology/octopus/internal/modules/media/domain"
)

// Repository 附件仓储（含 BLOB 列）。
type Repository interface {
	Create(ctx context.Context, a *domain.Asset) error
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Asset, error)
	// ListHead 列表（不带 data 大列）。
	ListHead(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.Asset, int64, error)
	Delete(ctx context.Context, ownerID, publicID string) error
}
