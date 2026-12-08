package database

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrate(db *gorm.DB, ms []*gormigrate.Migration) error {
	return gormigrate.New(db, gormigrate.DefaultOptions, ms).Migrate()
}
