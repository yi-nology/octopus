package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_05_agent",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&SessionModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("agent_sessions")
		},
	}}
}
