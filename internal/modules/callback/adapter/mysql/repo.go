package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/modules/callback/domain"
	"github.com/yi-nology/octopus/internal/modules/callback/port"
)

type Repository struct {
	db *gorm.DB
}

var _ port.WebhookRepository = (*Repository)(nil)

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func toDomain(m OutboundWebhookModel) *domain.Webhook {
	return &domain.Webhook{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, URL: m.URL,
		SecretCipher: m.SecretCipher, SecretKeyVersion: m.SecretKeyVersion,
		OnSuccess: m.OnSuccess, OnFailure: m.OnFailure,
		AllowLoopback: m.AllowLoopback, Enabled: m.Enabled,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func (r *Repository) Create(ctx context.Context, w *domain.Webhook) error {
	return r.db.WithContext(ctx).Create(&OutboundWebhookModel{
		PublicID: w.PublicID, OwnerID: w.OwnerID, URL: w.URL,
		SecretCipher: w.SecretCipher, SecretKeyVersion: w.SecretKeyVersion,
		OnSuccess: w.OnSuccess, OnFailure: w.OnFailure,
		AllowLoopback: w.AllowLoopback, Enabled: w.Enabled,
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}).Error
}

func (r *Repository) Update(ctx context.Context, w *domain.Webhook) error {
	return r.db.WithContext(ctx).Model(&OutboundWebhookModel{}).Where("public_id = ?", w.PublicID).
		Updates(map[string]any{
			"url": w.URL, "secret_cipher": w.SecretCipher,
			"secret_key_version": w.SecretKeyVersion,
			"on_success":         w.OnSuccess, "on_failure": w.OnFailure,
			"allow_loopback": w.AllowLoopback, "enabled": w.Enabled,
			"updated_at": w.UpdatedAt,
		}).Error
}

func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Webhook, error) {
	var m OutboundWebhookModel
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

func (r *Repository) List(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.Webhook, int64, error) {
	q := r.db.WithContext(ctx).Model(&OutboundWebhookModel{})
	if !all {
		q = q.Where("owner_id = ?", ownerID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []OutboundWebhookModel
	if err := q.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Webhook, 0, len(rows))
	for i := range rows {
		out = append(out, toDomain(rows[i]))
	}
	return out, total, nil
}

func (r *Repository) ListMatching(ctx context.Context, ownerID, event string) ([]*domain.Webhook, error) {
	var column string
	switch event {
	case domain.EventSendSucceeded:
		column = "on_success"
	case domain.EventSendFailed, domain.EventSendTest:
		column = "on_failure"
	default:
		return nil, nil
	}
	var rows []OutboundWebhookModel
	// column 来自 switch 白名单（非用户输入），直接拼进条件；用 ? 绑定会变成字符串字面量
	if err := r.db.WithContext(ctx).
		Where("owner_id = ? AND enabled = 1", ownerID).
		Where(column + " = 1").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.Webhook, 0, len(rows))
	for i := range rows {
		out = append(out, toDomain(rows[i]))
	}
	return out, nil
}

func (r *Repository) Delete(ctx context.Context, ownerID, publicID string) error {
	q := r.db.WithContext(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Delete(&OutboundWebhookModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}
