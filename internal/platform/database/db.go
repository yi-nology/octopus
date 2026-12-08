package database

import (
	"fmt"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/oekit/gormx"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	var d gorm.Dialector
	switch cfg.Driver {
	case "mysql":
		d = mysql.Open(cfg.DSN)
	case "sqlite", "":
		d = sqlite.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}
	return gormx.Open(d,
		gormx.WithConnectionPool(cfg.MaxOpenConns, cfg.MaxIdleConns, time.Hour),
		gormx.WithGormOptions(&gorm.Config{TranslateError: true}),
	)
}
