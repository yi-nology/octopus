package port

import (
	"context"

	"github.com/yi-nology/octopus-v2/internal/modules/subscriber/domain"
)

type PreferenceRepository interface {
	Upsert(ctx context.Context, p *domain.Preference) error
	GetByUID(ctx context.Context, uid string) (*domain.Preference, error)
	Delete(ctx context.Context, uid string) error
	List(ctx context.Context, page, pageSize int) ([]*domain.Preference, int64, error)
}
