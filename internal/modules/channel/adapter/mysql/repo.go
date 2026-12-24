package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/kernel/transaction"
	"github.com/yi-nology/octopus/internal/modules/channel/domain"
	"github.com/yi-nology/octopus/internal/modules/channel/port"
)

// nonNilBlob 把 nil 字节切片归一为空切片：ciphertext 列是 NOT NULL，
// 驱动对 nil []byte 绑 NULL 会触发约束失败，空凭据应落为空 blob。
func nonNilBlob(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) dbc(ctx context.Context) *gorm.DB {
	if tx, ok := transaction.TxFrom(ctx); ok {
		return tx.(*gorm.DB).WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) Create(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error {
	cfg, _ := json.Marshal(ch.Config)
	err := r.dbc(ctx).Transaction(func(tx *gorm.DB) error {
		m := ChannelModel{
			PublicID: ch.PublicID, OwnerID: ch.OwnerID, Name: ch.Name, Type: ch.Type,
			Status: string(ch.Status), ConfigJSON: cfg, CreatedAt: ch.CreatedAt, UpdatedAt: ch.UpdatedAt,
		}
		if err := tx.Create(&m).Error; err != nil {
			return err
		}
		ch.ID = m.ID
		cred.ChannelID = m.ID
		return tx.Create(&CredentialModel{
			ChannelID: m.ID, Ciphertext: nonNilBlob(cred.Ciphertext), KeyVersion: cred.KeyVersion, UpdatedAt: ch.UpdatedAt,
		}).Error
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return domain.ErrNameConflict
	}
	return err
}

func (r *Repository) Update(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error {
	cfg, _ := json.Marshal(ch.Config)
	return r.dbc(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&ChannelModel{}).Where("id = ?", ch.ID)
		if ch.OwnerID != "" {
			q = q.Where("owner_id = ?", ch.OwnerID)
		}
		res := q.Updates(map[string]any{
			"name": ch.Name, "status": string(ch.Status), "config_json": cfg, "updated_at": ch.UpdatedAt,
		})
		if res.Error != nil {
			if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
				return domain.ErrNameConflict
			}
			return res.Error
		}
		if res.RowsAffected == 0 {
			// MySQL 默认不返回 matched rows：值未变化时 RowsAffected=0，需回查确认存在
			var exists int64
			cq := tx.Model(&ChannelModel{}).Where("id = ?", ch.ID)
			if ch.OwnerID != "" {
				cq = cq.Where("owner_id = ?", ch.OwnerID)
			}
			if err := cq.Count(&exists).Error; err != nil {
				return err
			}
			if exists == 0 {
				return domain.ErrNotFound
			}
		}
		return tx.Save(&CredentialModel{
			ChannelID: ch.ID, Ciphertext: nonNilBlob(cred.Ciphertext), KeyVersion: cred.KeyVersion, UpdatedAt: ch.UpdatedAt,
		}).Error
	})
}

func (r *Repository) GetByID(ctx context.Context, id uint64) (*domain.Channel, error) {
	var m ChannelModel
	if err := r.dbc(ctx).First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomain(m), nil
}

func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Channel, error) {
	var m ChannelModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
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

func (r *Repository) List(ctx context.Context, f port.ListFilter) ([]*domain.Channel, int64, error) {
	q := r.dbc(ctx).Model(&ChannelModel{})
	if !f.All {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.Type != "" {
		q = q.Where("type = ?", f.Type)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ChannelModel
	if err := q.Order("created_at DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Channel, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDomain(m))
	}
	return out, total, nil
}

func (r *Repository) Archive(ctx context.Context, ownerID, publicID string) error {
	q := r.dbc(ctx).Model(&ChannelModel{}).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Updates(map[string]any{"status": string(domain.StatusArchived), "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *Repository) GetCredential(ctx context.Context, channelID uint64) (*domain.Credential, error) {
	var m CredentialModel
	if err := r.dbc(ctx).Where("channel_id = ?", channelID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &domain.Credential{ChannelID: m.ChannelID, Ciphertext: m.Ciphertext, KeyVersion: m.KeyVersion}, nil
}

func toDomain(m ChannelModel) *domain.Channel {
	var cfg map[string]any
	_ = json.Unmarshal(m.ConfigJSON, &cfg)
	return &domain.Channel{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Name: m.Name, Type: m.Type,
		Status: domain.Status(m.Status), Config: cfg, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
