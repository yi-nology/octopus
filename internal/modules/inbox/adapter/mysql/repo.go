package mysql

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/kernel/transaction"
	"github.com/yi-nology/octopus/internal/modules/inbox/domain"
	"github.com/yi-nology/octopus/internal/modules/inbox/port"
)

var _ port.ItemRepository = (*ItemRepository)(nil)

type ItemRepository struct {
	db *gorm.DB
}

func NewItemRepository(db *gorm.DB) *ItemRepository { return &ItemRepository{db: db} }

func (r *ItemRepository) dbc(ctx context.Context) *gorm.DB {
	if tx, ok := transaction.TxFrom(ctx); ok {
		return tx.(*gorm.DB).WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *ItemRepository) Create(ctx context.Context, i *domain.Item) error {
	m := ItemModel{
		PublicID: i.PublicID, OwnerID: i.OwnerID, Source: i.Source, Priority: i.Priority,
		Title: i.Title, Content: i.Content, CreatedAt: i.CreatedAt,
	}
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		return err
	}
	i.ID = m.ID
	return nil
}

func (r *ItemRepository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Item, error) {
	var m ItemModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		return nil, nf(err)
	}
	return toItem(m), nil
}

func (r *ItemRepository) List(ctx context.Context, f port.ItemFilter) ([]*domain.Item, int64, error) {
	q := r.dbc(ctx).Model(&ItemModel{})
	if f.OwnerID != "" {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.UnreadOnly {
		q = q.Where("read_at IS NULL")
	}
	if f.Source != "" {
		q = q.Where("source = ?", f.Source)
	}
	if f.Priority != "" {
		q = q.Where("priority = ?", f.Priority)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ItemModel
	if err := q.Order("created_at DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Item, 0, len(rows))
	for _, m := range rows {
		out = append(out, toItem(m))
	}
	return out, total, nil
}

func (r *ItemRepository) UnreadCount(ctx context.Context, ownerID string) (int64, error) {
	var n int64
	err := r.dbc(ctx).Model(&ItemModel{}).
		Where("owner_id = ? AND read_at IS NULL", ownerID).Count(&n).Error
	return n, err
}

func (r *ItemRepository) Read(ctx context.Context, ownerID string, publicIDs []string, all bool, now time.Time) (int64, error) {
	q := r.dbc(ctx).Model(&ItemModel{}).
		Where("owner_id = ? AND read_at IS NULL", ownerID)
	if !all {
		if len(publicIDs) == 0 {
			return 0, nil
		}
		q = q.Where("public_id IN ?", publicIDs)
	}
	res := q.Updates(map[string]any{"read_at": now})
	return res.RowsAffected, res.Error
}

func (r *ItemRepository) Undigested(ctx context.Context, ownerID string, cutoff time.Time, limit int) ([]*domain.Item, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows []ItemModel
	if err := r.dbc(ctx).
		Where("owner_id = ? AND digested_at IS NULL AND created_at > ?", ownerID, cutoff).
		Order("created_at ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.Item, 0, len(rows))
	for _, m := range rows {
		out = append(out, toItem(m))
	}
	return out, nil
}

func (r *ItemRepository) MarkDigested(ctx context.Context, ownerID string, ids []uint64, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	return r.dbc(ctx).Model(&ItemModel{}).
		Where("owner_id = ? AND id IN ?", ownerID, ids).
		Updates(map[string]any{"digested_at": now}).Error
}

// ------- digest configs -------

var _ port.DigestConfigRepository = (*DigestConfigRepository)(nil)

type DigestConfigRepository struct {
	ItemRepository
}

func NewDigestConfigRepository(db *gorm.DB) *DigestConfigRepository {
	return &DigestConfigRepository{db: db}
}

func (r *DigestConfigRepository) Create(ctx context.Context, c *domain.DigestConfig) error {
	m := toDigestModel(c)
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return domain.ErrNameConflict
		}
		return err
	}
	c.ID = m.ID
	return nil
}

func (r *DigestConfigRepository) Update(ctx context.Context, c *domain.DigestConfig) error {
	res := r.dbc(ctx).Model(&DigestConfigModel{}).
		Where("id = ? AND owner_id = ?", c.ID, c.OwnerID).
		Updates(map[string]any{
			"name": c.Name, "channel_id": c.ChannelID, "template_id": c.TemplateID,
			"window_hours": c.WindowHours, "enabled": c.Enabled, "updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
			return domain.ErrNameConflict
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		var exists int64
		if err := r.dbc(ctx).Model(&DigestConfigModel{}).
			Where("id = ? AND owner_id = ?", c.ID, c.OwnerID).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return domain.ErrNotFound
		}
	}
	return nil
}

func (r *DigestConfigRepository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.DigestConfig, error) {
	var m DigestConfigModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		return nil, nf(err)
	}
	return toDigestDomain(m), nil
}

func (r *DigestConfigRepository) List(ctx context.Context, ownerID string, all bool, page, pageSize int) ([]*domain.DigestConfig, int64, error) {
	q := r.dbc(ctx).Model(&DigestConfigModel{})
	if !all {
		q = q.Where("owner_id = ?", ownerID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []DigestConfigModel
	if err := q.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.DigestConfig, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDigestDomain(m))
	}
	return out, total, nil
}

func (r *DigestConfigRepository) Delete(ctx context.Context, ownerID, publicID string) error {
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Delete(&DigestConfigModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *DigestConfigRepository) DueConfigs(ctx context.Context, now time.Time, limit int) ([]*domain.DigestConfig, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []DigestConfigModel
	// 不能在 SQL 先 Limit 再在 Go 里筛 Due：前 limit 条全未到期时会把后面
	// 真正到期的配置饿死。取全部 enabled 逐条筛，凑满 limit 即停。
	if err := r.dbc(ctx).Where("enabled = ?", true).Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.DigestConfig, 0, limit)
	for _, m := range rows {
		c := toDigestDomain(m)
		if c.Due(now) {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *DigestConfigRepository) MarkRun(ctx context.Context, id uint64, now time.Time) error {
	return r.dbc(ctx).Model(&DigestConfigModel{}).Where("id = ?", id).
		Updates(map[string]any{"last_digest_at": now, "updated_at": now}).Error
}

func nf(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	return err
}

func toItem(m ItemModel) *domain.Item {
	return &domain.Item{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Source: m.Source,
		Priority: m.Priority, Title: m.Title, Content: m.Content,
		ReadAt: m.ReadAt, DigestedAt: m.DigestedAt, CreatedAt: m.CreatedAt,
	}
}

func toDigestDomain(m DigestConfigModel) *domain.DigestConfig {
	return &domain.DigestConfig{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Name: m.Name,
		ChannelID: m.ChannelID, TemplateID: m.TemplateID, WindowHours: m.WindowHours,
		Enabled: m.Enabled, LastDigestAt: m.LastDigestAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toDigestModel(c *domain.DigestConfig) DigestConfigModel {
	return DigestConfigModel{
		PublicID: c.PublicID, OwnerID: c.OwnerID, Name: c.Name,
		ChannelID: c.ChannelID, TemplateID: c.TemplateID, WindowHours: c.WindowHours,
		Enabled: c.Enabled, LastDigestAt: c.LastDigestAt,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}
