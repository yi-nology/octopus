package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/yi-nology/octopus-v2/internal/kernel/pagination"
	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/ingress/port"
)

type TicketDTO struct {
	ID              string     `json:"id"`
	IngestID        string     `json:"ingest_id,omitempty"`
	Fingerprint     string     `json:"fingerprint"`
	Source          string     `json:"source"`
	Status          string     `json:"status"`
	Severity        string     `json:"severity,omitempty"`
	Title           string     `json:"title,omitempty"`
	LastMessage     string     `json:"last_message,omitempty"`
	FirstSeenAt     time.Time  `json:"first_seen_at"`
	LastNotifiedAt  time.Time  `json:"last_notified_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	SuppressedCount int        `json:"suppressed_count"`
	EscalatedCount  int        `json:"escalated_count"`
	EscalateMax     int        `json:"escalate_max"`
	LastEscalatedAt *time.Time `json:"last_escalated_at,omitempty"`
}

func (a *App) ListTickets(ctx context.Context, ownerID string, all bool, status, source string, ingestPublicID string, page pagination.Page) (pagination.Result[TicketDTO], error) {
	var ingestID uint64
	if ingestPublicID != "" {
		ing, err := a.ingests.GetByPublicID(ctx, ownerID, ingestPublicID)
		if err != nil {
			return pagination.Result[TicketDTO]{}, err
		}
		ingestID = ing.ID
	}
	rows, total, err := a.tickets.List(ctx, port.TicketFilter{
		OwnerID: ownerID, All: all, Status: status, Source: source, IngestID: ingestID,
		Page: page.Page, PageSize: page.Size,
	})
	if err != nil {
		return pagination.Result[TicketDTO]{}, err
	}
	items := make([]TicketDTO, 0, len(rows))
	for _, t := range rows {
		items = append(items, toTicketDTO(t))
	}
	return pagination.Result[TicketDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) GetTicket(ctx context.Context, ownerID, publicID string) (*TicketDTO, error) {
	t, err := a.tickets.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	dto := toTicketDTO(t)
	return &dto, nil
}

// ResolveTicket 手动关单（误报运维面）。
func (a *App) ResolveTicket(ctx context.Context, ownerID, publicID string) error {
	t, err := a.tickets.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return err
	}
	return a.tickets.Resolve(ctx, t.ID, a.clock.Now())
}

// EscalateTick 升级巡检：超期 firing 工单重发最近通知，限次。
func (a *App) EscalateTick(ctx context.Context, now time.Time, limit int) (int, error) {
	due, err := a.tickets.EscalateDue(ctx, now, now, limit)
	if err != nil {
		return 0, err
	}
	escalated := 0
	for _, t := range due {
		prefix := fmt.Sprintf("⏰ [升级提醒 x%d] ", t.EscalatedCount+1)
		delivered := a.deliverTo(ctx, t.OwnerID, t.EscalateTargets, prefix+t.LastMessage)
		if delivered == 0 {
			continue
		}
		if err := a.tickets.MarkEscalated(ctx, t.ID, now); err != nil {
			slog.Default().Warn("escalate mark failed", "ticket", t.PublicID, "error", err)
			continue
		}
		escalated++
	}
	return escalated, nil
}

func toTicketDTO(t *domain.Ticket) TicketDTO {
	return TicketDTO{
		ID: t.PublicID, Fingerprint: t.Fingerprint, Source: t.Source,
		Status: string(t.Status), Severity: t.Severity, Title: t.Title,
		LastMessage: t.LastMessage, FirstSeenAt: t.FirstSeenAt,
		LastNotifiedAt: t.LastNotifiedAt, ResolvedAt: t.ResolvedAt,
		SuppressedCount: t.SuppressedCount, EscalatedCount: t.EscalatedCount,
		EscalateMax: t.EscalateMax, LastEscalatedAt: t.LastEscalatedAt,
	}
}
