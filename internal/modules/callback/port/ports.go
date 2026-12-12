package port

import (
	"context"

	"github.com/yi-nology/octopus/internal/modules/callback/domain"
)

// WebhookRepository 回调订阅仓储（加密密钥列 + 事件过滤查询）。
type WebhookRepository interface {
	Create(ctx context.Context, w *domain.Webhook) error
	Update(ctx context.Context, w *domain.Webhook) error
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Webhook, error)
	List(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.Webhook, int64, error)
	// ListMatching 某 owner 下命中该事件的启用订阅（终态钩子用，owner 空=全部）。
	ListMatching(ctx context.Context, ownerID, event string) ([]*domain.Webhook, error)
	Delete(ctx context.Context, ownerID, publicID string) error
}
