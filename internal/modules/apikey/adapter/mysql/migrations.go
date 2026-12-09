package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_09_apikey",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&APIKeyModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("api_keys")
		},
	}}
}
