package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/modules/ingress/port"
)

var _ port.IngestRepository = (*IngestRepository)(nil)

type IngestRepository struct{ baseRepo }

func NewIngestRepository(db *gorm.DB) *IngestRepository {
	return &IngestRepository{baseRepo{db: db}}
}

// ingestDupErr 区分唯一索引冲突：owner+name（名称冲突）与 token 冲突（跨方言
// 驱动错误文案都含索引名/列名，统一归类）。
func ingestDupErr(err error) error {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "uk_ingest_owner_name") ||
		(strings.Contains(msg, "ingests.owner_id") && strings.Contains(msg, "ingests.name")) ||
		strings.Contains(msg, "owner_id, name") {
		return domain.ErrNameConflict
	}
	return domain.ErrTokenConflict
}

// classifyConflict 兜底归类唯一冲突：SQLite 等驱动的重复键错误不含列名/索引名，
// 通过点查确认到底撞了 token 还是 (owner_id, name)；查不到时返回 nil 交回文案判断。
func (r *IngestRepository) classifyConflict(ctx context.Context, ownerID, name, token string, selfID uint64) error {
	if token != "" {
		q := r.dbc(ctx).Model(&IngestModel{}).Where("token = ?", token)
		if selfID > 0 {
			q = q.Where("id <> ?", selfID)
		}
		var n int64
		if err := q.Count(&n).Error; err == nil && n > 0 {
			return domain.ErrTokenConflict
		}
	}
	if ownerID != "" && name != "" {
		q := r.dbc(ctx).Model(&IngestModel{}).Where("owner_id = ? AND name = ?", ownerID, name)
		if selfID > 0 {
			q = q.Where("id <> ?", selfID)
		}
		var n int64
		if err := q.Count(&n).Error; err == nil && n > 0 {
			return domain.ErrNameConflict
		}
	}
	return nil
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
			if conflict := r.classifyConflict(ctx, i.OwnerID, i.Name, i.Token, 0); conflict != nil {
				return conflict
			}
			return ingestDupErr(err)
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
			if conflict := r.classifyConflict(ctx, i.OwnerID, i.Name, i.Token, i.ID); conflict != nil {
				return conflict
			}
			return ingestDupErr(res.Error)
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		var exists int64
		cq := r.dbc(ctx).Model(&IngestModel{}).Where("id = ?", i.ID)
		if i.OwnerID != "" {
			cq = cq.Where("owner_id = ?", i.OwnerID)
		}
		if err := cq.Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return domain.ErrNotFound
		}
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
