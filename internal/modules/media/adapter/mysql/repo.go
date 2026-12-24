package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/modules/media/domain"
	"github.com/yi-nology/octopus/internal/modules/media/port"
)

type Repository struct {
	db *gorm.DB
}

var _ port.Repository = (*Repository)(nil)

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func toDomain(m MediaModel) *domain.Asset {
	return &domain.Asset{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Filename: m.Filename,
		ContentType: m.ContentType, Size: m.Size, Data: m.Data, CreatedAt: m.CreatedAt,
	}
}

func (r *Repository) Create(ctx context.Context, a *domain.Asset) error {
	m := MediaModel{
		PublicID: a.PublicID, OwnerID: a.OwnerID, Filename: a.Filename,
		ContentType: a.ContentType, Size: a.Size, Data: a.Data, CreatedAt: a.CreatedAt,
	}
	if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
		return err
	}
	a.ID = m.ID
	return nil
}

func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Asset, error) {
	var m MediaModel
	q := r.db.WithContext(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomain(m), nil
}

func (r *Repository) ListHead(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.Asset, int64, error) {
	q := r.db.WithContext(ctx).Model(&MediaModel{})
	if !all {
		q = q.Where("owner_id = ?", ownerID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []MediaModel
	if err := q.Omit("data").Order("created_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Asset, 0, len(rows))
	for i := range rows {
		out = append(out, toDomain(rows[i]))
	}
	return out, total, nil
}

func (r *Repository) Delete(ctx context.Context, ownerID, publicID string) error {
	q := r.db.WithContext(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Delete(&MediaModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}
