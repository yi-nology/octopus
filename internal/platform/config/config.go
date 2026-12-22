package config

import (
	"fmt"
	"time"

	oekitconfig "github.com/oekit/core/config"
)

type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Database   DatabaseConfig   `yaml:"database"`
	Auth       AuthConfig       `yaml:"auth"`
	Encryption EncryptionConfig `yaml:"encryption"`
	Bots       BotsConfig       `yaml:"bots"`
	Outbox     OutboxConfig     `yaml:"outbox"`
	Telemetry  TelemetryConfig  `yaml:"telemetry"`
	// Timezone 墙钟时间口径（如 Asia/Shanghai；默认 UTC）：订阅免打扰窗口的
	// HH:MM 与前端展示均按该时区解释（quiet_start_min/end_min 是墙钟分钟偏移）。
	Timezone string `yaml:"timezone"`
}

type ServerConfig struct {
	Addr            string `yaml:"addr"`
	ReadTimeoutSec  int    `yaml:"read_timeout_sec"`
	WriteTimeoutSec int    `yaml:"write_timeout_sec"`
}

type DatabaseConfig struct {
	Driver       string `yaml:"driver"`
	DSN          string `yaml:"dsn"`
	MaxOpenConns int    `yaml:"max_open_conns"`
	MaxIdleConns int    `yaml:"max_idle_conns"`
}

type AuthConfig struct {
	DevUserID    string   `yaml:"dev_user_id"`
	AdminRoleIDs []string `yaml:"admin_role_ids"`
}

type EncryptionConfig struct {
	Key     string   `yaml:"key"`
	OldKeys []string `yaml:"old_keys"`
}

type BotsConfig struct {
	Dir          string        `yaml:"dir"`
	MaxInstances int           `yaml:"max_instances"`
	MemoryPages  uint32        `yaml:"memory_pages"`
	CallTimeout  time.Duration `yaml:"call_timeout"`
}

type OutboxConfig struct {
	Interval    time.Duration `yaml:"interval"`
	BatchSize   int           `yaml:"batch_size"`
	MaxAttempts int           `yaml:"max_attempts"`
	StaleAfter  time.Duration `yaml:"stale_after"`
}

type TelemetryConfig struct {
	MetricsAddr    string `yaml:"metrics_addr"`
	TracingEnabled bool   `yaml:"tracing_enabled"`
}

func Load(path string) (*Config, error) {
	var cfg Config
	if err := oekitconfig.LoadFile(path, &cfg, oekitconfig.WithStrict()); err != nil {
		return nil, err
	}
	cfg.applyDefaults()
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.ReadTimeoutSec == 0 {
		c.Server.ReadTimeoutSec = 30
	}
	if c.Server.WriteTimeoutSec == 0 {
		c.Server.WriteTimeoutSec = 30
	}
	if c.Database.MaxOpenConns == 0 {
		c.Database.MaxOpenConns = 50
	}
	if c.Database.MaxIdleConns == 0 {
		c.Database.MaxIdleConns = 10
	}
	// DevUserID 无默认值：生产必须由网关注入 X-Auth-*；只有 config-local 显式配置 dev_user_id。
	if c.Bots.Dir == "" {
		c.Bots.Dir = "./plugins/bots"
	}
	if c.Bots.MaxInstances == 0 {
		c.Bots.MaxInstances = 4
	}
	if c.Bots.MemoryPages == 0 {
		// 见 pkg/botplugin/wasm/host.go：1024 是 5MiB 附件出站的实测下限
		c.Bots.MemoryPages = 1024
	}
	if c.Bots.CallTimeout == 0 {
		c.Bots.CallTimeout = 30 * time.Second
	}
	if c.Outbox.Interval == 0 {
		c.Outbox.Interval = time.Second
	}
	if c.Outbox.BatchSize == 0 {
		c.Outbox.BatchSize = 20
	}
	if c.Outbox.MaxAttempts == 0 {
		c.Outbox.MaxAttempts = 5
	}
	if c.Outbox.StaleAfter == 0 {
		c.Outbox.StaleAfter = 5 * time.Minute
	}
	if c.Telemetry.MetricsAddr == "" {
		c.Telemetry.MetricsAddr = ":9090"
	}
	if c.Timezone == "" {
		c.Timezone = "UTC"
	}
}

// Location 解析 Timezone 为 *time.Location（无效时返回错误，启动期 fail-fast）。
func (c *Config) Location() (*time.Location, error) {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", c.Timezone, err)
	}
	return loc, nil
}
