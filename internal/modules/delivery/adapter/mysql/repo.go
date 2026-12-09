package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/port"
)

var _ port.JobRepository = (*Repository)(nil)
var _ port.AttemptRepository = (*Repository)(nil)

var errJobNotFound = kerrors.New(kerrors.CodeSendJobNotFound, "send job not found")
var errIdempotency = kerrors.New(kerrors.CodeIdempotencyConflict, "idempotency key already used")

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

func (r *Repository) Create(ctx context.Context, j *domain.Job) error {
	payload, _ := json.Marshal(j.Payload)
	var key *string
	if j.IdempotencyKey != "" {
		k := j.IdempotencyKey
		key = &k
	}
	m := SendJobModel{
		PublicID: j.PublicID, OwnerID: j.OwnerID, ChannelID: j.ChannelID, TemplateID: j.TemplateID,
		Status: string(j.Status), IdempotencyKey: key, PayloadJSON: payload,
		AttemptCount: j.AttemptCount, MaxAttempts: j.MaxAttempts, NextAttemptAt: j.NextAttemptAt,
		LastErrorCode: j.LastErrorCode, LastErrorMessage: j.LastErrorMessage,
		StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt,
	}
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return errIdempotency
		}
		return err
	}
	j.ID = m.ID
	return nil
}

func (r *Repository) GetByID(ctx context.Context, id uint64) (*domain.Job, error) {
	var m SendJobModel
	if err := r.dbc(ctx).First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errJobNotFound
		}
		return nil, err
	}
	return toJob(m), nil
}

func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Job, error) {
	var m SendJobModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errJobNotFound
		}
		return nil, err
	}
	return toJob(m), nil
}

func (r *Repository) GetByIdempotency(ctx context.Context, channelID uint64, key string) (*domain.Job, error) {
	if key == "" {
		return nil, errJobNotFound
	}
	var m SendJobModel
	if err := r.dbc(ctx).Where("channel_id = ? AND idempotency_key = ?", channelID, key).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errJobNotFound
		}
		return nil, err
	}
	return toJob(m), nil
}

func (r *Repository) ListByOwner(ctx context.Context, ownerID string, status string, page, pageSize int) ([]*domain.Job, int64, error) {
	q := r.dbc(ctx).Model(&SendJobModel{})
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []SendJobModel
	if err := q.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Job, 0, len(rows))
	for _, m := range rows {
		out = append(out, toJob(m))
	}
	return out, total, nil
}

func (r *Repository) ClaimNext(ctx context.Context, limit int, now time.Time) ([]*domain.Job, error) {
	if limit <= 0 {
		limit = 20
	}
	var out []*domain.Job
	err := r.dbc(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []SendJobModel
		if err := tx.Where("status = ? AND next_attempt_at <= ?", string(domain.JobPending), now).
			Order("next_attempt_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			res := tx.Model(&SendJobModel{}).
				Where("id = ? AND status = ?", row.ID, string(domain.JobPending)).
				Updates(map[string]any{
					"status":        string(domain.JobProcessing),
					"started_at":    now,
					"attempt_count": row.AttemptCount + 1,
					"updated_at":    now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 1 {
				row.Status = string(domain.JobProcessing)
				row.AttemptCount++
				row.StartedAt = &now
				row.UpdatedAt = now
				out = append(out, toJob(row))
			}
		}
		return nil
	})
	return out, err
}

func (r *Repository) MarkSucceeded(ctx context.Context, id uint64, now time.Time) error {
	return r.dbc(ctx).Model(&SendJobModel{}).
		Where("id = ? AND status = ?", id, string(domain.JobProcessing)).
		Updates(map[string]any{
			"status": string(domain.JobSucceeded), "finished_at": now, "updated_at": now,
			"last_error_code": "", "last_error_message": "",
		}).Error
}

func (r *Repository) MarkFailed(ctx context.Context, id uint64, now time.Time, code, msg string) error {
	return r.dbc(ctx).Model(&SendJobModel{}).
		Where("id = ? AND status = ?", id, string(domain.JobProcessing)).
		Updates(map[string]any{
			"status": string(domain.JobFailed), "finished_at": now, "updated_at": now,
			"last_error_code": code, "last_error_message": msg,
		}).Error
}

func (r *Repository) ScheduleRetry(ctx context.Context, id uint64, next time.Time, code, msg string) error {
	return r.dbc(ctx).Model(&SendJobModel{}).
		Where("id = ? AND status = ?", id, string(domain.JobProcessing)).
		Updates(map[string]any{
			"status": string(domain.JobPending), "next_attempt_at": next, "updated_at": time.Now().UTC(),
			"last_error_code": code, "last_error_message": msg, "started_at": nil, "finished_at": nil,
		}).Error
}

func (r *Repository) RequeueStale(ctx context.Context, before time.Time) (int64, error) {
	now := time.Now().UTC()
	res := r.dbc(ctx).Model(&SendJobModel{}).
		Where("status = ? AND started_at < ?", string(domain.JobProcessing), before).
		Updates(map[string]any{
			"status": string(domain.JobPending), "next_attempt_at": now, "updated_at": now, "started_at": nil,
		})
	return res.RowsAffected, res.Error
}

func (r *Repository) CreateAttempt(ctx context.Context, a *domain.Attempt) error {
	m := SendAttemptModel{
		JobID: a.JobID, AttemptNo: a.AttemptNo, Status: string(a.Status), HTTPStatus: a.HTTPStatus,
		DurationMS: a.DurationMS, ResponseExcerpt: a.ResponseExcerpt, ErrorCode: a.ErrorCode,
		ErrorMessage: a.ErrorMessage, StartedAt: a.StartedAt, FinishedAt: a.FinishedAt,
	}
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		return err
	}
	a.ID = m.ID
	return nil
}

func (r *Repository) ListByJobID(ctx context.Context, jobID uint64) ([]*domain.Attempt, error) {
	var rows []SendAttemptModel
	if err := r.dbc(ctx).Where("job_id = ?", jobID).Order("attempt_no ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.Attempt, 0, len(rows))
	for _, m := range rows {
		out = append(out, toAttempt(m))
	}
	return out, nil
}

func toJob(m SendJobModel) *domain.Job {
	var payload domain.Payload
	_ = json.Unmarshal(m.PayloadJSON, &payload)
	key := ""
	if m.IdempotencyKey != nil {
		key = *m.IdempotencyKey
	}
	return &domain.Job{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, ChannelID: m.ChannelID, TemplateID: m.TemplateID,
		IdempotencyKey: key, Status: domain.JobStatus(m.Status), Payload: payload,
		AttemptCount: m.AttemptCount, MaxAttempts: m.MaxAttempts, NextAttemptAt: m.NextAttemptAt,
		LastErrorCode: m.LastErrorCode, LastErrorMessage: m.LastErrorMessage,
		StartedAt: m.StartedAt, FinishedAt: m.FinishedAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toAttempt(m SendAttemptModel) *domain.Attempt {
	return &domain.Attempt{
		ID: m.ID, JobID: m.JobID, AttemptNo: m.AttemptNo, Status: domain.AttemptStatus(m.Status),
		HTTPStatus: m.HTTPStatus, DurationMS: m.DurationMS, ResponseExcerpt: m.ResponseExcerpt,
		ErrorCode: m.ErrorCode, ErrorMessage: m.ErrorMessage, StartedAt: m.StartedAt, FinishedAt: m.FinishedAt,
	}
}
