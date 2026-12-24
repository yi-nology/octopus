package mysql

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/modules/ingress/port"
)

var _ port.TicketRepository = (*TicketRepository)(nil)

type TicketRepository struct{ baseRepo }

func NewTicketRepository(db *gorm.DB) *TicketRepository {
	return &TicketRepository{baseRepo{db: db}}
}

func (r *TicketRepository) Create(ctx context.Context, t *domain.Ticket) error {
	m := toTicketModel(t, nil, nil)
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			// 并发建单兜底：回读已有行回填给调用方
			existing, getErr := r.FindByFingerprint(ctx, t.IngestID, t.Fingerprint)
			if getErr == nil && existing != nil {
				*t = *existing
				return nil
			}
			return err
		}
		return err
	}
	t.ID = m.ID
	t.PublicID = m.PublicID
	return nil
}

func (r *TicketRepository) Update(ctx context.Context, t *domain.Ticket) error {
	m := toTicketModel(t, nil, nil)
	return r.dbc(ctx).Model(&TicketModel{}).Where("id = ?", t.ID).Updates(map[string]any{
		"status": m.Status, "severity": m.Severity, "title": m.Title, "last_message": m.LastMessage,
		"last_notified_at": m.LastNotifiedAt, "resolved_at": m.ResolvedAt,
		"suppressed_count": m.SuppressedCount, "escalate_targets_json": m.EscalateTargetsJSON,
		"escalate_after_min": m.EscalateAfterMin, "escalate_max": m.EscalateMax,
		"escalated_count": m.EscalatedCount, "last_escalated_at": m.LastEscalatedAt,
		"updated_at": time.Now().UTC(),
	}).Error
}

func (r *TicketRepository) GetByID(ctx context.Context, id uint64) (*domain.Ticket, error) {
	var m TicketModel
	if err := r.dbc(ctx).First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrTicketNotFound
		}
		return nil, err
	}
	return toTicket(m), nil
}

func (r *TicketRepository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Ticket, error) {
	var m TicketModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrTicketNotFound
		}
		return nil, err
	}
	return toTicket(m), nil
}

func (r *TicketRepository) FindByFingerprint(ctx context.Context, ingestID uint64, fp string) (*domain.Ticket, error) {
	var m TicketModel
	err := r.dbc(ctx).Where("ingest_id = ? AND fingerprint = ?", ingestID, fp).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toTicket(m), nil
}

func (r *TicketRepository) List(ctx context.Context, f port.TicketFilter) ([]*domain.Ticket, int64, error) {
	q := r.dbc(ctx).Model(&TicketModel{})
	if !f.All {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Source != "" {
		q = q.Where("source = ?", f.Source)
	}
	if f.IngestID != 0 {
		q = q.Where("ingest_id = ?", f.IngestID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []TicketModel
	if err := q.Order("last_notified_at DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Ticket, 0, len(rows))
	for _, m := range rows {
		out = append(out, toTicket(m))
	}
	return out, total, nil
}

func (r *TicketRepository) IncrementSuppressed(ctx context.Context, id uint64) error {
	return r.dbc(ctx).Model(&TicketModel{}).Where("id = ?", id).
		Update("suppressed_count", gorm.Expr("suppressed_count + 1")).Error
}

func (r *TicketRepository) Resolve(ctx context.Context, id uint64, now time.Time) error {
	res := r.dbc(ctx).Model(&TicketModel{}).
		Where("id = ? AND status = ?", id, string(domain.StatusFiring)).
		Updates(map[string]any{
			"status": string(domain.StatusResolved), "resolved_at": now, "updated_at": now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrTicketNotFound
	}
	return nil
}

func (r *TicketRepository) EscalateDue(ctx context.Context, before time.Time, now time.Time, limit int) ([]*domain.Ticket, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []TicketModel
	// 不能在 SQL 先 Limit 再在 Go 里按 per-row after_min 筛到期：前面 limit 条
	// 未到期（after_min 很大）的工单会把后面已到期的工单饿死。取候选后逐条筛，
	// 凑满 limit 即停。
	if err := r.dbc(ctx).
		Where("status = ? AND escalate_after_min > 0 AND escalated_count < escalate_max AND last_notified_at < ?",
			string(domain.StatusFiring), before).
		Order("last_notified_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.Ticket, 0, limit)
	for _, m := range rows {
		tk := toTicket(m)
		if tk.DueForEscalate(now) {
			out = append(out, tk)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *TicketRepository) MarkEscalated(ctx context.Context, id uint64, now time.Time) error {
	// 条件更新：只对仍在 firing 且未达上限的工单累计升级次数
	return r.dbc(ctx).Model(&TicketModel{}).
		Where("id = ? AND status = ? AND escalated_count < escalate_max", id, string(domain.StatusFiring)).
		Updates(map[string]any{
			"escalated_count":   gorm.Expr("escalated_count + 1"),
			"last_escalated_at": now, "updated_at": now,
		}).Error
}
