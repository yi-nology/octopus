package mysql

import "time"

// MediaModel 媒体附件（字节整列入库，随行删除）。
type MediaModel struct {
	ID          uint64    `gorm:"primaryKey;autoIncrement"`
	PublicID    string    `gorm:"type:char(26);not null;uniqueIndex:uk_media_public_id"`
	OwnerID     string    `gorm:"type:varchar(64);not null;index:idx_media_owner_id"`
	Filename    string    `gorm:"type:varchar(256);not null"`
	ContentType string    `gorm:"type:varchar(128);not null"`
	Size        int       `gorm:"not null"`
	Data        []byte    `gorm:"type:blob;not null"`
	CreatedAt   time.Time `gorm:"not null"`
}

func (MediaModel) TableName() string { return "media_assets" }
