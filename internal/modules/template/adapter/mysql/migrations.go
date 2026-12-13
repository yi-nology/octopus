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
	}, {
		// 模板市场：visibility 列（存量行默认 private，不自动公开）
		ID: "20261213_01_template_visibility",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&TemplateModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropColumn(&TemplateModel{}, "Visibility")
		},
	}}
}
