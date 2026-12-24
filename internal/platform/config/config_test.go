package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	oekitconfig "github.com/oekit/core/config"
	"github.com/stretchr/testify/require"
)

func writeEnvConfig(t *testing.T, env, body string) {
	t.Helper()
	t.Setenv("LOG_LEVEL", "")
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "etc"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "etc", "config-"+env+".yaml"), []byte(body), 0o600))
	t.Chdir(dir)
}

func TestLoadDefaultsAndStrict(t *testing.T) {
	writeEnvConfig(t, "test", `
server: {addr: ":8080"}
database: {driver: sqlite, dsn: "file:test.db"}
encryption: {key: "test-key"}
`)
	cfg, err := Load("test")
	require.NoError(t, err)
	require.Equal(t, 30, cfg.Server.ReadTimeoutSec)
	require.Equal(t, 30, cfg.Server.WriteTimeoutSec)
	require.Equal(t, 4, cfg.Bots.MaxInstances)
	require.Equal(t, uint32(1024), cfg.Bots.MemoryPages)
	require.Equal(t, 30*time.Second, cfg.Bots.CallTimeout)
	require.Equal(t, time.Second, cfg.Outbox.Interval)
	require.Equal(t, 20, cfg.Outbox.BatchSize)
	require.Equal(t, 5, cfg.Outbox.MaxAttempts)
	require.Equal(t, 5*time.Minute, cfg.Outbox.StaleAfter)
	require.Equal(t, ":9090", cfg.Telemetry.MetricsAddr)
	require.Equal(t, "info", cfg.Log.Level)
	require.Equal(t, "UTC", cfg.Timezone)
	require.Empty(t, cfg.Auth.DevUserID)

	writeEnvConfig(t, "test", "nosuchkey: 1\n")
	_, err = Load("test")
	require.Error(t, err)
	require.Contains(t, err.Error(), "nosuchkey")
}

func TestEnvOverlayOverridesYAML(t *testing.T) {
	writeEnvConfig(t, "test", `
server: {addr: ":8080"}
database: {driver: sqlite, dsn: "file:test.db"}
bots: {dir: "./bots", max_instances: 2, memory_pages: 1024, call_timeout: 30s}
timezone: UTC
`)
	t.Setenv("OCTOPUS_SERVER_ADDR", ":9999")
	t.Setenv("OCTOPUS_BOTS_MAX_INSTANCES", "9")
	t.Setenv("OCTOPUS_OUTBOX_INTERVAL", "250ms")
	t.Setenv("OCTOPUS_AUTH_ADMIN_ROLE_IDS", "1,2")
	t.Setenv("OCTOPUS_TIMEZONE", "Asia/Shanghai")

	cfg, err := Load("test")
	require.NoError(t, err)
	require.Equal(t, ":9999", cfg.Server.Addr)
	require.Equal(t, 9, cfg.Bots.MaxInstances)
	require.Equal(t, 250*time.Millisecond, cfg.Outbox.Interval)
	require.Equal(t, []string{"1", "2"}, cfg.Auth.AdminRoleIDs)
	require.Equal(t, "Asia/Shanghai", cfg.Timezone)
}

func TestExplicitZeroOverridesDefault(t *testing.T) {
	writeEnvConfig(t, "test", `
database: {driver: sqlite, dsn: "file:test.db"}
telemetry: {metrics_addr: ""}
`)
	cfg, err := Load("test")
	require.NoError(t, err)
	require.Empty(t, cfg.Telemetry.MetricsAddr, "显式空值必须保留，不被 default tag 覆盖")
}

func TestTimezoneDefaultAndLocation(t *testing.T) {
	var c Config
	require.NoError(t, oekitconfig.ApplyTagPasses(&c, nil))
	require.Equal(t, "UTC", c.Timezone)
	loc, err := c.Location()
	require.NoError(t, err)
	require.Equal(t, time.UTC, loc)

	c.Timezone = "Asia/Shanghai"
	loc, err = c.Location()
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", loc.String())

	c.Timezone = "Mars/Olympus"
	_, err = c.Location()
	require.Error(t, err, "invalid IANA name must fail fast")
}

// TestShippedConfigsStrict 守护 etc/config-*.yaml 的键面：未知键（拼错/遗留字段）
// 在 CI 构建期暴露，而不是部署时 Load 拒载。
func TestShippedConfigsStrict(t *testing.T) {
	t.Setenv("LOG_LEVEL", "")
	for _, env := range []string{"local", "prod"} {
		t.Run(env, func(t *testing.T) {
			path := filepath.Join("..", "..", "..", "etc", "config-"+env+".yaml")
			var c Config
			require.NoError(t, oekitconfig.LoadFile(path, &c, oekitconfig.WithStrict()))
			require.NoError(t, oekitconfig.ValidateTags(&c))
			require.Equal(t, ":8080", c.Server.Addr)
			require.Equal(t, uint32(1024), c.Bots.MemoryPages)
			require.Equal(t, "UTC", c.Timezone)
		})
	}
}

func TestValidateRejectsBadSemantics(t *testing.T) {
	base := func() *Config {
		c := &Config{}
		require.NoError(t, oekitconfig.ApplyTagPasses(c, nil))
		c.Database.Driver = "sqlite"
		c.Database.DSN = "file:test.db"
		return c
	}
	require.NoError(t, base().Validate())

	cases := []struct {
		name string
		mut  func(*Config)
		want string
	}{
		{"empty dsn", func(c *Config) { c.Database.DSN = " " }, "database.dsn"},
		{"bad driver", func(c *Config) { c.Database.Driver = "oracle" }, "unsupported"},
		{"idle>open", func(c *Config) { c.Database.MaxOpenConns = 1; c.Database.MaxIdleConns = 2 }, "max_idle_conns"},
		{"bad timeout", func(c *Config) { c.Server.ReadTimeoutSec = 0 }, "timeout"},
		{"bad body", func(c *Config) { c.Server.MaxRequestBodyMB = 999 }, "max_request_body_mb"},
		{"bad bots", func(c *Config) { c.Bots.MaxInstances = 0 }, "max_instances"},
		{"bad memory", func(c *Config) { c.Bots.MemoryPages = 8 }, "memory_pages"},
		{"bad outbox", func(c *Config) { c.Outbox.BatchSize = 0 }, "batch_size"},
		{"bad log", func(c *Config) { c.Log.Level = "verbose" }, "log.level"},
		{"bad tz", func(c *Config) { c.Timezone = "Mars/Olympus" }, "timezone"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			tc.mut(c)
			require.ErrorContains(t, c.Validate(), tc.want)
		})
	}
}

func TestLogLevelEnvOverlay(t *testing.T) {
	writeEnvConfig(t, "test", "database: {driver: sqlite, dsn: \"file:test.db\"}\nlog: {level: warn}\n")
	t.Setenv("LOG_LEVEL", "debug")
	cfg, err := Load("test")
	require.NoError(t, err)
	require.Equal(t, "debug", cfg.Log.Level)
}

// TestLoadBootstrapPrefersConfigYAML 钉住 Docker 镜像约定：
// etc/config.yaml（构建时由 config-{env}.yaml 重命名）优先于 etc/config-{env}.yaml。
func TestLoadBootstrapPrefersConfigYAML(t *testing.T) {
	writeEnvConfig(t, "local", "server: {addr: \":8081\"}\ndatabase: {driver: sqlite, dsn: \"file:test.db\"}\n")
	require.NoError(t, os.WriteFile("etc/config.yaml", []byte("server: {addr: \":8082\"}\ndatabase: {driver: sqlite, dsn: \"file:test.db\"}\n"), 0o600))
	cfg, err := Load("local")
	require.NoError(t, err)
	require.Equal(t, ":8082", cfg.Server.Addr)
}
