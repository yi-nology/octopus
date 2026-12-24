package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"gorm.io/datatypes"

	"github.com/yi-nology/octopus/internal/modules/subscriber/domain"
	"github.com/yi-nology/octopus/internal/modules/subscriber/port"
)

var _ port.PreferenceRepository = (*PreferenceRepository)(nil)

type PreferenceRepository struct {
	db *gorm.DB
}

func NewPreferenceRepository(db *gorm.DB) *PreferenceRepository {
	return &PreferenceRepository{db: db}
}

func (r *PreferenceRepository) Upsert(ctx context.Context, p *domain.Preference) error {
	m := toModel(p)
	// uid 主键 upsert：存在则全量更新（GORM Save 以主键为准）
	var existing PreferenceModel
	err := r.db.WithContext(ctx).First(&existing, "uid = ?", p.UID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
				return err
			}
			p.CreatedAt = m.CreatedAt
			p.UpdatedAt = m.UpdatedAt
			return nil
		}
		return err
	}
	res := r.db.WithContext(ctx).Model(&PreferenceModel{}).Where("uid = ?", p.UID).Updates(map[string]any{
		"channels_json": m.ChannelsJSON, "sources_json": m.SourcesJSON,
		"quiet_start_min": m.QuietStartMin, "quiet_end_min": m.QuietEndMin,
		"enabled": m.Enabled, "updated_at": time.Now().UTC(),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		var exists int64
		if err := r.db.WithContext(ctx).Model(&PreferenceModel{}).
			Where("uid = ?", p.UID).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return domain.ErrNotFound
		}
	}
	return nil
}

func (r *PreferenceRepository) GetByUID(ctx context.Context, uid string) (*domain.Preference, error) {
	var m PreferenceModel
	if err := r.db.WithContext(ctx).First(&m, "uid = ?", uid).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomain(m), nil
}

func (r *PreferenceRepository) Delete(ctx context.Context, uid string) error {
	res := r.db.WithContext(ctx).Where("uid = ?", uid).Delete(&PreferenceModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PreferenceRepository) List(ctx context.Context, page, pageSize int) ([]*domain.Preference, int64, error) {
	var total int64
	if err := r.db.WithContext(ctx).Model(&PreferenceModel{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []PreferenceModel
	if err := r.db.WithContext(ctx).Order("updated_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Preference, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDomain(m))
	}
	return out, total, nil
}

func toStrings(b datatypes.JSON) []string {
	var out []string
	_ = json.Unmarshal(b, &out)
	return out
}

func mustJSON(v []string) datatypes.JSON {
	b, _ := json.Marshal(v)
	return b
}

func toModel(p *domain.Preference) PreferenceModel {
	return PreferenceModel{
		UID: p.UID, ChannelsJSON: mustJSON(p.Channels), SourcesJSON: mustJSON(p.Sources),
		QuietStartMin: p.QuietStartMin, QuietEndMin: p.QuietEndMin, Enabled: p.Enabled,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func toDomain(m PreferenceModel) *domain.Preference {
	return &domain.Preference{
		UID: m.UID, Channels: toStrings(m.ChannelsJSON), Sources: toStrings(m.SourcesJSON),
		QuietStartMin: m.QuietStartMin, QuietEndMin: m.QuietEndMin, Enabled: m.Enabled,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
