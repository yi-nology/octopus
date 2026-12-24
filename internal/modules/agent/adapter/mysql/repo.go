package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/kernel/transaction"
	"github.com/yi-nology/octopus/internal/modules/agent/domain"
	"github.com/yi-nology/octopus/internal/modules/agent/port"
)

var _ port.SessionRepository = (*SessionRepository)(nil)

type SessionRepository struct {
	db *gorm.DB
}

func NewSessionRepository(db *gorm.DB) *SessionRepository {
	return &SessionRepository{db: db}
}

func (r *SessionRepository) dbc(ctx context.Context) *gorm.DB {
	if tx, ok := transaction.TxFrom(ctx); ok {
		return tx.(*gorm.DB).WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *SessionRepository) Create(ctx context.Context, s *domain.Session) error {
	m := toModel(s)
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			// 并发建会话兜底：回读已有行回填
			existing, getErr := r.FindBySessionID(ctx, s.OwnerID, s.SessionID)
			if getErr == nil && existing != nil {
				*s = *existing
				return nil
			}
		}
		return err
	}
	s.ID = m.ID
	s.PublicID = m.PublicID
	return nil
}

func (r *SessionRepository) Update(ctx context.Context, s *domain.Session) error {
	return r.dbc(ctx).Model(&SessionModel{}).Where("id = ?", s.ID).Updates(map[string]any{
		"state": string(s.State), "reminder_worthy": s.ReminderWorthy, "priority": string(s.Priority),
		"last_event": s.LastEvent, "last_message": s.LastMessage, "last_notification": s.LastNotification,
		"project": s.Project, "branch": s.Branch, "model": s.Model, "agent": s.Agent,
		"acked_by": s.AckedBy, "acked_at": s.AckedAt, "ack_reason": s.AckReason,
		"last_ack_action": s.LastAckAction, "escalate_targets_json": mustJSON(s.EscalateTargets),
		"escalate_after_min": s.EscalateAfterMin, "escalate_max": s.EscalateMax,
		"escalated_count": s.EscalatedCount, "last_escalated_at": s.LastEscalatedAt,
		"updated_at": time.Now().UTC(),
	}).Error
}

func (r *SessionRepository) GetByID(ctx context.Context, id uint64) (*domain.Session, error) {
	var m SessionModel
	if err := r.dbc(ctx).First(&m, id).Error; err != nil {
		return nil, nf(err)
	}
	return toDomainSession(m), nil
}

func (r *SessionRepository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Session, error) {
	var m SessionModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		return nil, nf(err)
	}
	return toDomainSession(m), nil
}

func (r *SessionRepository) FindBySessionID(ctx context.Context, ownerID, sessionID string) (*domain.Session, error) {
	var m SessionModel
	if err := r.dbc(ctx).Where("owner_id = ? AND session_id = ?", ownerID, sessionID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toDomainSession(m), nil
}

func (r *SessionRepository) List(ctx context.Context, f port.SessionFilter) ([]*domain.Session, int64, error) {
	q := r.dbc(ctx).Model(&SessionModel{})
	if !f.All {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.State != "" {
		q = q.Where("state = ?", f.State)
	}
	if f.Priority != "" {
		q = q.Where("priority = ?", f.Priority)
	}
	if f.Agent != "" {
		q = q.Where("agent = ?", f.Agent)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []SessionModel
	if err := q.Order("last_event_at DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Session, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDomainSession(m))
	}
	return out, total, nil
}

func (r *SessionRepository) ReminderDue(ctx context.Context, now time.Time, limit int) ([]*domain.Session, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []SessionModel
	// 同 digest/ticket：SQL Limit 先于 per-row after_min 到期判定会饿死后续到期会话，
	// 改为取候选后逐条筛，凑满 limit 即停。
	if err := r.dbc(ctx).
		Where("reminder_worthy = ? AND acked_at IS NULL AND escalate_after_min > 0 AND escalated_count < escalate_max AND last_event_at < ?",
			true, now).
		Order("last_event_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.Session, 0, limit)
	for _, m := range rows {
		s := toDomainSession(m)
		if s.DueForReminder(now) {
			out = append(out, s)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *SessionRepository) MarkReminded(ctx context.Context, id uint64, now time.Time) error {
	// 条件更新防并发/重入把提醒次数推过 escalate_max
	return r.dbc(ctx).Model(&SessionModel{}).
		Where("id = ? AND escalated_count < escalate_max", id).
		Updates(map[string]any{
			"escalated_count":   gorm.Expr("escalated_count + 1"),
			"last_escalated_at": now,
			"updated_at":        now,
		}).Error
}

func nf(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	return err
}

func mustJSON(v []string) []byte {
	b, _ := json.Marshal(v)
	return b
}

func toDomainSession(m SessionModel) *domain.Session {
	var targets []string
	_ = json.Unmarshal(m.EscalateTargetsJSON, &targets)
	return &domain.Session{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, IngestID: m.IngestID,
		SessionID: m.SessionID, Agent: m.Agent, State: domain.State(m.State),
		ReminderWorthy: m.ReminderWorthy, Priority: domain.Priority(m.Priority),
		LastEvent: m.LastEvent, LastMessage: m.LastMessage, LastNotification: m.LastNotification,
		Project: m.Project, Branch: m.Branch, Model: m.Model,
		AckedBy: m.AckedBy, AckedAt: m.AckedAt, AckReason: m.AckReason, LastAckAction: m.LastAckAction,
		EscalateTargets: targets, EscalateAfterMin: m.EscalateAfterMin,
		EscalateMax: m.EscalateMax, EscalatedCount: m.EscalatedCount, LastEscalatedAt: m.LastEscalatedAt,
		FirstSeenAt: m.FirstSeenAt, LastEventAt: m.LastEventAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toModel(s *domain.Session) SessionModel {
	return SessionModel{
		PublicID: s.PublicID, OwnerID: s.OwnerID, IngestID: s.IngestID,
		SessionID: s.SessionID, Agent: s.Agent, State: string(s.State),
		ReminderWorthy: s.ReminderWorthy, Priority: string(s.Priority),
		LastEvent: s.LastEvent, LastMessage: s.LastMessage, LastNotification: s.LastNotification,
		Project: s.Project, Branch: s.Branch, Model: s.Model,
		AckedBy: s.AckedBy, AckedAt: s.AckedAt, AckReason: s.AckReason, LastAckAction: s.LastAckAction,
		EscalateTargetsJSON: mustJSON(s.EscalateTargets), EscalateAfterMin: s.EscalateAfterMin,
		EscalateMax: s.EscalateMax, EscalatedCount: s.EscalatedCount, LastEscalatedAt: s.LastEscalatedAt,
		FirstSeenAt: s.FirstSeenAt, LastEventAt: s.LastEventAt, CreatedAt: s.FirstSeenAt, UpdatedAt: s.LastEventAt,
	}
}
