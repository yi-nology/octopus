package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_01_channel",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&ChannelModel{}, &CredentialModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("channel_credentials", "channels")
		},
	}}
}
