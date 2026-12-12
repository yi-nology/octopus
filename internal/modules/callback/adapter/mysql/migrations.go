package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// Migrations 出站回调表。新模块迁移必须与模块同一提交登记 migrations/all.go。
func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261212_10_callback",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&OutboundWebhookModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("outbound_webhooks")
		},
	}}
}
