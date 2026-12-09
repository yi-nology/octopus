package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
)

type SessionFilter struct {
	OwnerID  string
	All      bool
	State    string
	Priority string
	Agent    string
	Page     int
	PageSize int
}

type SessionRepository interface {
	Create(ctx context.Context, s *domain.Session) error
	Update(ctx context.Context, s *domain.Session) error
	GetByID(ctx context.Context, id uint64) (*domain.Session, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Session, error)
	FindBySessionID(ctx context.Context, ownerID, sessionID string) (*domain.Session, error)
	List(ctx context.Context, f SessionFilter) ([]*domain.Session, int64, error)
	ReminderDue(ctx context.Context, now time.Time, limit int) ([]*domain.Session, error)
	MarkReminded(ctx context.Context, id uint64, now time.Time) error
}

// ReminderSender 提醒重发出站（delivery app 适配）。
type ReminderSender interface {
	QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error
}
