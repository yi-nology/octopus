package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type TemplateModel struct {
	ID            uint64         `gorm:"primaryKey;autoIncrement"`
	PublicID      string         `gorm:"type:char(26);not null;uniqueIndex:uk_template_public_id"`
	OwnerID       string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_template_owner_name,priority:1;index:idx_template_owner_status,priority:1"`
	Name          string         `gorm:"type:varchar(128);not null;uniqueIndex:uk_template_owner_name,priority:2"`
	Description   string         `gorm:"type:varchar(512);not null;default:''"`
	Content       string         `gorm:"type:mediumtext;not null"`
	VariablesJSON datatypes.JSON `gorm:"type:json;not null"`
	Status        string         `gorm:"type:varchar(16);not null;index:idx_template_owner_status,priority:2"`
	Visibility    string         `gorm:"type:varchar(16);not null;default:'private';index:idx_template_visibility"`
	Version       int            `gorm:"not null;default:1"`
	CreatedAt     time.Time      `gorm:"not null"`
	UpdatedAt     time.Time      `gorm:"not null"`
}

func (TemplateModel) TableName() string { return "templates" }
