package mysql

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/modules/apikey/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/apikey/port"
)

var _ port.Repository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, k *domain.APIKey) error {
	m := toModel(k)
	if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
		return err
	}
	k.ID = m.ID
	return nil
}

func (r *Repository) Update(ctx context.Context, k *domain.APIKey) error {
	res := r.db.WithContext(ctx).Model(&APIKeyModel{}).
		Where("id = ? AND owner_id = ?", k.ID, k.OwnerID).
		Updates(map[string]any{
			"name": k.Name, "rate_limit_per_min": k.RateLimitPerMin,
			"enabled": k.Enabled, "updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.APIKey, error) {
	var m APIKeyModel
	q := r.db.WithContext(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		return nil, nf(err)
	}
	return toDomain(m), nil
}

func (r *Repository) FindByPrefix(ctx context.Context, prefix string) ([]*domain.APIKey, error) {
	var rows []APIKeyModel
	if err := r.db.WithContext(ctx).Where("key_prefix = ?", prefix).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.APIKey, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDomain(m))
	}
	return out, nil
}

// FindByHash prefix 索引定位候选 + 全量哈希精确匹配（唯一索引兜底）。
func (r *Repository) FindByHash(ctx context.Context, prefix, keyHash string) (*domain.APIKey, error) {
	var m APIKeyModel
	err := r.db.WithContext(ctx).
		Where("key_prefix = ? AND key_hash = ?", prefix, keyHash).
		First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toDomain(m), nil
}

func (r *Repository) List(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.APIKey, int64, error) {
	q := r.db.WithContext(ctx).Model(&APIKeyModel{})
	if !all {
		q = q.Where("owner_id = ?", ownerID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []APIKeyModel
	if err := q.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.APIKey, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDomain(m))
	}
	return out, total, nil
}

func (r *Repository) Delete(ctx context.Context, ownerID, publicID string) error {
	q := r.db.WithContext(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Delete(&APIKeyModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *Repository) TouchLastUsed(ctx context.Context, publicID string, now time.Time) error {
	return r.db.WithContext(ctx).Model(&APIKeyModel{}).Where("public_id = ?", publicID).
		Updates(map[string]any{"last_used_at": now, "updated_at": now}).Error
}

func nf(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	return err
}

func toDomain(m APIKeyModel) *domain.APIKey {
	return &domain.APIKey{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Name: m.Name,
		KeyHash: m.KeyHash, KeyPrefix: m.KeyPrefix, RateLimitPerMin: m.RateLimitPerMin,
		Enabled: m.Enabled, LastUsedAt: m.LastUsedAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toModel(k *domain.APIKey) APIKeyModel {
	return APIKeyModel{
		PublicID: k.PublicID, OwnerID: k.OwnerID, Name: k.Name,
		KeyHash: k.KeyHash, KeyPrefix: k.KeyPrefix, RateLimitPerMin: k.RateLimitPerMin,
		Enabled: k.Enabled, LastUsedAt: k.LastUsedAt,
		CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}
