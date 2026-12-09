package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type SessionModel struct {
	ID        uint64 `gorm:"primaryKey;autoIncrement"`
	PublicID  string `gorm:"type:char(26);not null;uniqueIndex:uk_session_public_id"`
	OwnerID   string `gorm:"type:varchar(64);not null;uniqueIndex:uk_session_owner_sid,priority:1;index:idx_session_owner_state,priority:1;index:idx_session_owner_event,priority:1"`
	IngestID  uint64 `gorm:"not null;index"`
	SessionID string `gorm:"type:varchar(128);not null;uniqueIndex:uk_session_owner_sid,priority:2"`
	Agent     string `gorm:"type:varchar(32);not null;default:'';index"`

	State            string `gorm:"type:varchar(24);not null;index:idx_session_owner_state,priority:2"`
	ReminderWorthy   bool   `gorm:"not null;default:false;index"`
	Priority         string `gorm:"type:varchar(16);not null;default:'info'"`
	LastEvent        string `gorm:"type:varchar(64);not null;default:''"`
	LastMessage      string `gorm:"type:text;not null"`
	LastNotification string `gorm:"type:mediumtext;not null"`
	Project          string `gorm:"type:varchar(256);not null;default:''"`
	Branch           string `gorm:"type:varchar(128);not null;default:''"`
	Model            string `gorm:"type:varchar(64);not null;default:''"`

	AckedBy       string `gorm:"type:varchar(64);not null;default:''"`
	AckedAt       *time.Time
	AckReason     string `gorm:"type:varchar(256);not null;default:''"`
	LastAckAction string `gorm:"type:varchar(16);not null;default:''"`

	EscalateTargetsJSON datatypes.JSON `gorm:"type:json;not null"`
	EscalateAfterMin    int            `gorm:"not null;default:0"`
	EscalateMax         int            `gorm:"not null;default:0"`
	EscalatedCount      int            `gorm:"not null;default:0"`
	LastEscalatedAt     *time.Time

	FirstSeenAt time.Time `gorm:"not null"`
	LastEventAt time.Time `gorm:"not null;index:idx_session_owner_event,priority:2"`
	CreatedAt   time.Time `gorm:"not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

func (SessionModel) TableName() string { return "agent_sessions" }
