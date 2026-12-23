package database

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/oekit/gormx"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/platform/config"
)

// EnsureSQLiteDir 为 SQLite 文件型 DSN 预建父目录（:memory:/相对当前目录/空路径跳过）。
// DSN 支持 "file:path?query" 与裸 "path" 两种形态。
func EnsureSQLiteDir(dsn string) error {
	path := strings.TrimPrefix(dsn, "file:")
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if path == "" || path == ":memory:" || strings.HasPrefix(dsn, "file::memory:") {
		return nil
	}
	dir := filepath.Dir(path)
	if dir == "." || dir == string(filepath.Separator) || dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create sqlite dir %s: %w", dir, err)
	}
	return nil
}

func Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	var d gorm.Dialector
	switch cfg.Driver {
	case "mysql":
		d = mysql.Open(cfg.DSN)
	case "sqlite", "":
		if err := EnsureSQLiteDir(cfg.DSN); err != nil {
			return nil, err
		}
		d = sqlite.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}
	return gormx.Open(d,
		gormx.WithConnectionPool(cfg.MaxOpenConns, cfg.MaxIdleConns, time.Hour),
		gormx.WithGormOptions(&gorm.Config{TranslateError: true}),
	)
}
