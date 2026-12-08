package testkit

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/oekit/gormx"
	"gorm.io/gorm"
)

func NewSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "test.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gormx.Open(sqlite.Open(dsn), gormx.WithGormOptions(&gorm.Config{TranslateError: true}))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
