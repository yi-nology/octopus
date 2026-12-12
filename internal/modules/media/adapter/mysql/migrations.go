package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// Migrations 媒体附件表。新模块迁移必须与模块同一提交登记 migrations/all.go。
func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261212_11_media",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&MediaModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("media_assets")
		},
	}}
}
