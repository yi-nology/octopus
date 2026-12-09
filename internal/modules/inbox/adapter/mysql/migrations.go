package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_07_inbox",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&ItemModel{}, &DigestConfigModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("digest_configs", "inbox_items")
		},
	}}
}
