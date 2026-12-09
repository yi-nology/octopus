package mysql

import "time"

type APIKeyModel struct {
	ID              uint64 `gorm:"primaryKey;autoIncrement"`
	PublicID        string `gorm:"type:char(26);not null;uniqueIndex:uk_apikey_public_id"`
	OwnerID         string `gorm:"type:varchar(64);not null;index"`
	Name            string `gorm:"type:varchar(128);not null"`
	KeyHash         string `gorm:"type:varchar(64);not null;uniqueIndex:uk_apikey_hash"`
	KeyPrefix       string `gorm:"type:varchar(16);not null;index"`
	RateLimitPerMin int    `gorm:"not null;default:0"`
	Enabled         bool   `gorm:"not null"`
	LastUsedAt      *time.Time
	CreatedAt       time.Time `gorm:"not null"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (APIKeyModel) TableName() string { return "api_keys" }
