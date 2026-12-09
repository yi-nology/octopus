package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type PreferenceModel struct {
	UID           string         `gorm:"type:varchar(64);primaryKey"`
	ChannelsJSON  datatypes.JSON `gorm:"type:json;not null"`
	SourcesJSON   datatypes.JSON `gorm:"type:json;not null"`
	QuietStartMin int            `gorm:"not null;default:0"`
	QuietEndMin   int            `gorm:"not null;default:0"`
	Enabled       bool           `gorm:"not null"`
	CreatedAt     time.Time      `gorm:"not null"`
	UpdatedAt     time.Time      `gorm:"not null"`
}

func (PreferenceModel) TableName() string { return "subscribers" }
