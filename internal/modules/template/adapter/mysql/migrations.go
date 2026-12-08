package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_02_template",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&TemplateModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("templates")
		},
	}}
}
