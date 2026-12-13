package port

import (
	"context"

	"github.com/yi-nology/octopus/internal/modules/template/domain"
)

type ListFilter struct {
	OwnerID    string
	All        bool
	Status     string
	Visibility string
	Page       int
	PageSize   int
}

type Repository interface {
	Create(ctx context.Context, t *domain.Template) error
	Update(ctx context.Context, t *domain.Template) error
	GetByID(ctx context.Context, id uint64) (*domain.Template, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Template, error)
	List(ctx context.Context, f ListFilter) ([]*domain.Template, int64, error)
	Archive(ctx context.Context, ownerID, publicID string) error
}

type Renderer interface {
	RenderByID(ctx context.Context, ownerID, publicID string, vars map[string]any) (string, error)
	// RenderText 直接渲染给定模板文本（无 scope、无变量声明校验）。
	RenderText(ctx context.Context, content string, vars map[string]any) (string, error)
}
