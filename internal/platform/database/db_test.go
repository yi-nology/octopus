package database

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/platform/config"
)

func TestEnsureSQLiteDir(t *testing.T) {
	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "nested", "db", "octopus.db") + "?_pragma=busy_timeout(5000)"
	require.NoError(t, EnsureSQLiteDir(dsn))
	info, err := os.Stat(filepath.Join(dir, "nested", "db"))
	require.NoError(t, err)
	require.True(t, info.IsDir())

	// 内存库 / 当前目录 / 已有系统目录：no-op 不报错
	for _, dsn := range []string{
		"file:testdb?mode=memory&cache=shared",
		"file::memory:?cache=shared",
		":memory:",
		"file:octopus.db",
		"file:/tmp/octopus.db?_pragma=journal_mode(WAL)",
	} {
		require.NoError(t, EnsureSQLiteDir(dsn), dsn)
	}
}

// SQLite 文件型 DSN 的父目录由 Open 统一预建（octopusd / octopus-migrate 同享）。
func TestOpenSQLiteCreatesParentDir(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "dir", "octopus.db")
	db, err := Open(config.DatabaseConfig{
		Driver: "sqlite", DSN: "file:" + dbPath, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec("CREATE TABLE t (id INTEGER)").Error)
	_, err = os.Stat(dbPath)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
}

func TestOpenRejectsUnknownDriver(t *testing.T) {
	_, err := Open(config.DatabaseConfig{Driver: "oracle", DSN: "x"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "oracle")
}
