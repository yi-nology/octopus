package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_03_delivery",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&SendJobModel{}, &SendAttemptModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("send_attempts", "send_jobs")
		},
	}}
}
