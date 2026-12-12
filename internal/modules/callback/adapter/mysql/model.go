package mysql

import "time"

// OutboundWebhookModel 出站回调订阅（secret 以 secretx 密文存储）。
type OutboundWebhookModel struct {
	ID               uint64    `gorm:"primaryKey;autoIncrement"`
	PublicID         string    `gorm:"type:char(26);not null;uniqueIndex:uk_webhook_public_id"`
	OwnerID          string    `gorm:"type:varchar(64);not null;index:idx_webhook_owner_id"`
	URL              string    `gorm:"type:varchar(512);not null"`
	SecretCipher     []byte    `gorm:"type:blob"`
	SecretKeyVersion string    `gorm:"type:varchar(32);not null"`
	OnSuccess        bool      `gorm:"not null"`
	OnFailure        bool      `gorm:"not null"`
	AllowLoopback    bool      `gorm:"not null"`
	Enabled          bool      `gorm:"not null"`
	CreatedAt        time.Time `gorm:"not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (OutboundWebhookModel) TableName() string { return "outbound_webhooks" }
