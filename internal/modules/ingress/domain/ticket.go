package domain

import "time"

// Ticket 告警工单：按 ingest+fingerprint 建单，承载去重窗口与升级链。
type Ticket struct {
	ID          uint64
	PublicID    string
	OwnerID     string
	IngestID    uint64
	Fingerprint string
	Source      string
	Status      Status
	Severity    string
	Title       string
	LastMessage string

	FirstSeenAt    time.Time
	LastNotifiedAt time.Time
	ResolvedAt     *time.Time

	SuppressedCount int

	EscalateTargets  []string
	EscalateAfterMin int
	EscalateMax      int
	EscalatedCount   int
	LastEscalatedAt  *time.Time
}

// NextEscalateAt 下次升级到期时间。
func (t *Ticket) NextEscalateAt() time.Time {
	base := t.LastNotifiedAt
	if t.LastEscalatedAt != nil && t.LastEscalatedAt.After(base) {
		base = *t.LastEscalatedAt
	}
	return base.Add(time.Duration(t.EscalateAfterMin) * time.Minute)
}

// DueForEscalate 是否到期待升级（worker 用）。
func (t *Ticket) DueForEscalate(now time.Time) bool {
	if t.Status != StatusFiring || len(t.EscalateTargets) == 0 ||
		t.EscalateAfterMin <= 0 || t.EscalatedCount >= t.EscalateMax {
		return false
	}
	return !now.Before(t.NextEscalateAt())
}
