package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type SendJobModel struct {
	ID               uint64         `gorm:"primaryKey;autoIncrement"`
	PublicID         string         `gorm:"type:char(26);not null;uniqueIndex:uk_job_public_id"`
	OwnerID          string         `gorm:"type:varchar(64);not null;index:idx_job_owner_created,priority:1"`
	ChannelID        uint64         `gorm:"not null;index:idx_job_channel_created,priority:1;uniqueIndex:uk_job_channel_idem,priority:1"`
	TemplateID       *uint64        `gorm:"index:idx_job_template"`
	Status           string         `gorm:"type:varchar(16);not null;index:idx_job_status_next,priority:1"`
	IdempotencyKey   *string        `gorm:"type:varchar(128);uniqueIndex:uk_job_channel_idem,priority:2"`
	PayloadJSON      datatypes.JSON `gorm:"type:json;not null"`
	AttemptCount     int            `gorm:"not null;default:0"`
	MaxAttempts      int            `gorm:"not null;default:5"`
	NextAttemptAt    time.Time      `gorm:"not null;index:idx_job_status_next,priority:2"`
	LastErrorCode    string         `gorm:"type:varchar(64);not null;default:''"`
	LastErrorMessage string         `gorm:"type:text;not null;default:''"`
	StartedAt        *time.Time
	FinishedAt       *time.Time
	CreatedAt        time.Time `gorm:"not null;index:idx_job_owner_created,priority:2;index:idx_job_channel_created,priority:2"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (SendJobModel) TableName() string { return "send_jobs" }

type SendAttemptModel struct {
	ID              uint64     `gorm:"primaryKey;autoIncrement"`
	JobID           uint64     `gorm:"not null;uniqueIndex:uk_attempt_job_no,priority:1;index:idx_attempt_job_started,priority:1"`
	AttemptNo       int        `gorm:"not null;uniqueIndex:uk_attempt_job_no,priority:2"`
	Status          string     `gorm:"type:varchar(16);not null"`
	HTTPStatus      *int       `gorm:"column:http_status"`
	DurationMS      int        `gorm:"not null;default:0"`
	ResponseExcerpt string     `gorm:"type:varchar(2048);not null;default:''"`
	ErrorCode       string     `gorm:"type:varchar(64);not null;default:''"`
	ErrorMessage    string     `gorm:"type:text;not null;default:''"`
	StartedAt       time.Time  `gorm:"not null;index:idx_attempt_job_started,priority:2"`
	FinishedAt      *time.Time
}

func (SendAttemptModel) TableName() string { return "send_attempts" }