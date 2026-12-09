package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type IngestModel struct {
	ID         uint64         `gorm:"primaryKey;autoIncrement"`
	PublicID   string         `gorm:"type:char(26);not null;uniqueIndex:uk_ingest_public_id"`
	OwnerID    string         `gorm:"type:varchar(64);not null;index:idx_ingest_owner_status,priority:1"`
	Name       string         `gorm:"type:varchar(128);not null;uniqueIndex:uk_ingest_owner_name,priority:2"`
	Source     string         `gorm:"type:varchar(32);not null"`
	Token      string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_ingest_token"`
	Status     string         `gorm:"type:varchar(16);not null;index:idx_ingest_owner_status,priority:2"`
	ConfigJSON datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt  time.Time      `gorm:"not null"`
	UpdatedAt  time.Time      `gorm:"not null"`
}

func (IngestModel) TableName() string { return "ingests" }

type TicketModel struct {
	ID              uint64    `gorm:"primaryKey;autoIncrement"`
	PublicID        string    `gorm:"type:char(26);not null;uniqueIndex:uk_ticket_public_id"`
	OwnerID         string    `gorm:"type:varchar(64);not null;index:idx_ticket_owner_status,priority:1"`
	IngestID        uint64    `gorm:"not null;uniqueIndex:uk_ticket_ingest_fp,priority:1;index:idx_ticket_ingest_status,priority:1"`
	Fingerprint     string    `gorm:"type:varchar(128);not null;uniqueIndex:uk_ticket_ingest_fp,priority:2"`
	Source          string    `gorm:"type:varchar(32);not null"`
	Status          string    `gorm:"type:varchar(16);not null;index:idx_ticket_owner_status,priority:2;index:idx_ticket_ingest_status,priority:2;index:idx_ticket_status_notify,priority:1"`
	Severity        string    `gorm:"type:varchar(32);not null;default:''"`
	Title           string    `gorm:"type:varchar(256);not null;default:''"`
	LastMessage     string    `gorm:"type:mediumtext;not null"`
	FirstSeenAt     time.Time `gorm:"not null"`
	LastNotifiedAt  time.Time `gorm:"not null;index:idx_ticket_status_notify,priority:2"`
	ResolvedAt      *time.Time
	SuppressedCount int `gorm:"not null;default:0"`

	EscalateTargetsJSON datatypes.JSON `gorm:"type:json;not null"`
	EscalateAfterMin    int            `gorm:"not null;default:0"`
	EscalateMax         int            `gorm:"not null;default:0"`
	EscalatedCount      int            `gorm:"not null;default:0"`
	LastEscalatedAt     *time.Time
	CreatedAt           time.Time `gorm:"not null"`
	UpdatedAt           time.Time `gorm:"not null"`
}

func (TicketModel) TableName() string { return "alert_tickets" }
