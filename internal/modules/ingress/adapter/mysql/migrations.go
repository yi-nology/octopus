package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_04_ingress",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&IngestModel{}, &TicketModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("alert_tickets", "ingests")
		},
	}}
}
