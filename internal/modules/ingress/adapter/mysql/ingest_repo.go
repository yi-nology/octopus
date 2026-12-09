package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/ingress/port"
)

var _ port.IngestRepository = (*IngestRepository)(nil)

type IngestRepository struct{ baseRepo }

func NewIngestRepository(db *gorm.DB) *IngestRepository {
	return &IngestRepository{baseRepo{db: db}}
}

func (r *IngestRepository) Create(ctx context.Context, i *domain.Ingest) error {
	cfg, _ := json.Marshal(i.Config)
	m := IngestModel{
		PublicID: i.PublicID, OwnerID: i.OwnerID, Name: i.Name, Source: i.Source,
		Token: i.Token, Status: string(i.Status), ConfigJSON: cfg,
		CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return domain.ErrTokenConflict
		}
		return err
	}
	i.ID = m.ID
	return nil
}

func (r *IngestRepository) Update(ctx context.Context, i *domain.Ingest) error {
	cfg, _ := json.Marshal(i.Config)
	q := r.dbc(ctx).Model(&IngestModel{}).Where("id = ?", i.ID)
	if i.OwnerID != "" {
		q = q.Where("owner_id = ?", i.OwnerID)
	}
	res := q.Updates(map[string]any{
		"name": i.Name, "status": string(i.Status), "config_json": cfg,
		"token": i.Token, "updated_at": i.UpdatedAt,
	})
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
			return domain.ErrTokenConflict
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *IngestRepository) GetByID(ctx context.Context, id uint64) (*domain.Ingest, error) {
	var m IngestModel
	if err := r.dbc(ctx).First(&m, id).Error; err != nil {
		return nil, notFound(err)
	}
	return toIngest(m), nil
}

func (r *IngestRepository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Ingest, error) {
	var m IngestModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		return nil, notFound(err)
	}
	return toIngest(m), nil
}

func (r *IngestRepository) GetByToken(ctx context.Context, token string) (*domain.Ingest, error) {
	var m IngestModel
	if err := r.dbc(ctx).Where("token = ?", token).First(&m).Error; err != nil {
		return nil, notFound(err)
	}
	return toIngest(m), nil
}

func (r *IngestRepository) List(ctx context.Context, f port.IngestFilter) ([]*domain.Ingest, int64, error) {
	q := r.dbc(ctx).Model(&IngestModel{})
	if !f.All {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []IngestModel
	if err := q.Order("created_at DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Ingest, 0, len(rows))
	for _, m := range rows {
		out = append(out, toIngest(m))
	}
	return out, total, nil
}

func (r *IngestRepository) Archive(ctx context.Context, ownerID, publicID string) error {
	q := r.dbc(ctx).Model(&IngestModel{}).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Updates(map[string]any{
		"status": string(domain.IngestArchived), "updated_at": time.Now().UTC(),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}
