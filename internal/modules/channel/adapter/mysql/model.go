package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type ChannelModel struct {
	ID         uint64         `gorm:"primaryKey;autoIncrement"`
	PublicID   string         `gorm:"type:char(26);not null;uniqueIndex:uk_channel_public_id"`
	OwnerID    string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_channel_owner_name,priority:1;index:idx_channel_owner_type_status,priority:1"`
	Name       string         `gorm:"type:varchar(128);not null;uniqueIndex:uk_channel_owner_name,priority:2"`
	Type       string         `gorm:"type:varchar(32);not null;index:idx_channel_owner_type_status,priority:2"`
	Status     string         `gorm:"type:varchar(16);not null;index:idx_channel_owner_type_status,priority:3"`
	ConfigJSON datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt  time.Time      `gorm:"not null;index:idx_channel_created_at"`
	UpdatedAt  time.Time      `gorm:"not null"`
}

func (ChannelModel) TableName() string { return "channels" }

type CredentialModel struct {
	ChannelID  uint64    `gorm:"primaryKey;autoIncrement:false"`
	Ciphertext []byte    `gorm:"type:mediumblob;not null"`
	KeyVersion string    `gorm:"type:varchar(32);not null"`
	UpdatedAt  time.Time `gorm:"not null"`
}

func (CredentialModel) TableName() string { return "channel_credentials" }
