package database

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func TestOpenSQLiteAndTx(t *testing.T) {
	db, err := Open(config.DatabaseConfig{
		Driver:       "sqlite",
		DSN:          "file:testdb?mode=memory&cache=shared&_pragma=busy_timeout(5000)",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)").Error)
	tm := NewTxManager(db)
	require.NoError(t, tm.Within(context.Background(), func(ctx context.Context) error {
		txAny, ok := transaction.TxFrom(ctx)
		require.True(t, ok)
		tx, ok := txAny.(*gorm.DB)
		require.True(t, ok)
		return tx.WithContext(ctx).Exec("INSERT INTO t(v) VALUES ('x')").Error
	}))
	var n int64
	require.NoError(t, db.Table("t").Count(&n).Error)
	require.Equal(t, int64(1), n)
}

func TestOpenRejectsUnknownDriver(t *testing.T) {
	_, err := Open(config.DatabaseConfig{Driver: "oracle", DSN: "x"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "oracle")
}
