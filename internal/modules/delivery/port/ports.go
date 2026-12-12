package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus/internal/modules/delivery/domain"
)

type Message struct {
	Content  string
	Format   string
	Metadata map[string]any
}

type Result struct {
	StatusCode int
	Body       string
	RetryAfter time.Duration
}

type Notifier interface {
	Send(ctx context.Context, bot string, config map[string]any, msg Message) (Result, error)
}

// MediaResolver 附件读取（media app 实现）：owner scope，返回 base64 供 WASM 出站。
type MediaResolver interface {
	ResolveBase64(ctx context.Context, ownerID, publicID string) (b64, filename, contentType string, err error)
}

type JobRepository interface {
	Create(ctx context.Context, j *domain.Job) error
	GetByID(ctx context.Context, id uint64) (*domain.Job, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Job, error)
	GetByIdempotency(ctx context.Context, channelID uint64, key string) (*domain.Job, error)
	ListByOwner(ctx context.Context, ownerID string, status string, page, pageSize int) ([]*domain.Job, int64, error)
	ClaimNext(ctx context.Context, limit int, now time.Time) ([]*domain.Job, error)
	MarkSucceeded(ctx context.Context, id uint64, now time.Time) error
	MarkFailed(ctx context.Context, id uint64, now time.Time, code, msg string) error
	ScheduleRetry(ctx context.Context, id uint64, next time.Time, code, msg string) error
	RequeueStale(ctx context.Context, before time.Time) (int64, error)
}

// TerminalHook 投递终态钩子（callback 模块实现）：失败只记日志，不影响投递结果。
type TerminalHook interface {
	OnSendTerminal(ctx context.Context, job *domain.Job)
}

type AttemptRepository interface {
	CreateAttempt(ctx context.Context, a *domain.Attempt) error
	ListByJobID(ctx context.Context, jobID uint64) ([]*domain.Attempt, error)
}
