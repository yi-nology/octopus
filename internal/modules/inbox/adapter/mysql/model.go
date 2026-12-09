package mysql

import (
	"time"
)

type ItemModel struct {
	ID         uint64     `gorm:"primaryKey;autoIncrement"`
	PublicID   string     `gorm:"type:char(26);not null;uniqueIndex:uk_inbox_public_id"`
	OwnerID    string     `gorm:"type:varchar(64);not null;index:idx_inbox_owner_read,priority:1;index:idx_inbox_owner_created,priority:1;index:idx_inbox_owner_digested,priority:1"`
	Source     string     `gorm:"type:varchar(32);not null;default:''"`
	Priority   string     `gorm:"type:varchar(16);not null;default:'info'"`
	Title      string     `gorm:"type:varchar(256);not null;default:''"`
	Content    string     `gorm:"type:mediumtext;not null"`
	ReadAt     *time.Time `gorm:"index:idx_inbox_owner_read,priority:2"`
	DigestedAt *time.Time `gorm:"index:idx_inbox_owner_digested,priority:2"`
	CreatedAt  time.Time  `gorm:"not null;index:idx_inbox_owner_created,priority:2"`
}

func (ItemModel) TableName() string { return "inbox_items" }

type DigestConfigModel struct {
	ID           uint64     `gorm:"primaryKey;autoIncrement"`
	PublicID     string     `gorm:"type:char(26);not null;uniqueIndex:uk_digest_public_id"`
	OwnerID      string     `gorm:"type:varchar(64);not null;index"`
	Name         string     `gorm:"type:varchar(128);not null;uniqueIndex:uk_digest_owner_name,priority:1"`
	ChannelID    string     `gorm:"type:char(26);not null"`
	TemplateID   string     `gorm:"type:char(26);not null;default:''"`
	WindowHours  int        `gorm:"not null;default:24"`
	Enabled      bool       `gorm:"not null;index:idx_digest_enabled_last,priority:1"`
	LastDigestAt *time.Time `gorm:"index:idx_digest_enabled_last,priority:2"` // NULL = 未跑过
	CreatedAt    time.Time  `gorm:"not null"`
	UpdatedAt    time.Time  `gorm:"not null"`
}

func (DigestConfigModel) TableName() string { return "digest_configs" }
