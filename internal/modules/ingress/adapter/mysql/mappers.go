package mysql

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	return err
}

func toIngest(m IngestModel) *domain.Ingest {
	var cfg domain.Config
	_ = json.Unmarshal(m.ConfigJSON, &cfg)
	return &domain.Ingest{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Name: m.Name,
		Source: m.Source, Token: m.Token, Status: domain.IngestStatus(m.Status),
		Config: cfg, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func toTicket(m TicketModel) *domain.Ticket {
	var targets []string
	_ = json.Unmarshal(m.EscalateTargetsJSON, &targets)
	return &domain.Ticket{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, IngestID: m.IngestID,
		Fingerprint: m.Fingerprint, Source: m.Source, Status: domain.Status(m.Status),
		Severity: m.Severity, Title: m.Title, LastMessage: m.LastMessage,
		FirstSeenAt: m.FirstSeenAt, LastNotifiedAt: m.LastNotifiedAt, ResolvedAt: m.ResolvedAt,
		SuppressedCount: m.SuppressedCount,
		EscalateTargets: targets, EscalateAfterMin: m.EscalateAfterMin,
		EscalateMax: m.EscalateMax, EscalatedCount: m.EscalatedCount,
		LastEscalatedAt: m.LastEscalatedAt,
	}
}

func toTicketModel(t *domain.Ticket, first *time.Time, seen *time.Time) TicketModel {
	targets, _ := json.Marshal(t.EscalateTargets)
	var resolvedAt *time.Time
	if t.Status == domain.StatusResolved && t.ResolvedAt != nil {
		resolvedAt = t.ResolvedAt
	}
	fs := t.FirstSeenAt
	if first != nil {
		fs = *first
	}
	ln := t.LastNotifiedAt
	if seen != nil {
		ln = *seen
	}
	return TicketModel{
		ID: t.ID, PublicID: t.PublicID, OwnerID: t.OwnerID, IngestID: t.IngestID,
		Fingerprint: t.Fingerprint, Source: t.Source, Status: string(t.Status),
		Severity: t.Severity, Title: t.Title,
		LastMessage: t.LastMessage, FirstSeenAt: fs, LastNotifiedAt: ln, ResolvedAt: resolvedAt,
		SuppressedCount:     t.SuppressedCount,
		EscalateTargetsJSON: targets, EscalateAfterMin: t.EscalateAfterMin,
		EscalateMax: t.EscalateMax, EscalatedCount: t.EscalatedCount,
		LastEscalatedAt: t.LastEscalatedAt,
		CreatedAt:       t.FirstSeenAt, UpdatedAt: t.LastNotifiedAt,
	}
}
