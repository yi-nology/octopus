package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadDefaultsAndStrict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
server: {addr: ":8080"}
database: {driver: sqlite, dsn: "file:test.db"}
encryption: {key: "test-key"}
`), 0o600))
	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, 30, cfg.Server.ReadTimeoutSec)
	require.Equal(t, 4, cfg.Bots.MaxInstances)
	require.Equal(t, 20, cfg.Outbox.BatchSize)
	require.Empty(t, cfg.Auth.DevUserID)

	require.NoError(t, os.WriteFile(path, []byte("nosuchkey: 1\n"), 0o600))
	_, err = Load(path)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nosuchkey")
}
