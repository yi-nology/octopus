// Package config 提供配置加载。
//
// 统一配置模型（对齐 org 内其他 oekit 服务）：
//   - YAML 配置文件位于仓库根 etc/config.yaml 或 etc/config-{env}.yaml；
//   - 通过 oekit/core/config 加载（严格模式：未知键拒载）；
//   - 文件值作为基线，环境变量通过 oekit config 的 env tag + ApplyEnvOverlay
//     覆盖 YAML（保持部署侧 env 覆盖能力，且不受 YAML 文本转义问题影响）。
//
// env 优先级：env 显式设置（含 false/0/空串）> YAML 显式值 > default tag。
package config

import (
	"fmt"
	"strings"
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
	Log        LogConfig        `yaml:"log"`
	// Timezone 墙钟时间口径（如 Asia/Shanghai；默认 UTC）：订阅免打扰窗口的
	// HH:MM 与前端展示均按该时区解释（quiet_start_min/end_min 是墙钟分钟偏移）。
	Timezone string `yaml:"timezone" env:"OCTOPUS_TIMEZONE" default:"UTC"`
}

type ServerConfig struct {
	Addr            string `yaml:"addr" env:"OCTOPUS_SERVER_ADDR" default:":8080"`
	ReadTimeoutSec  int    `yaml:"read_timeout_sec" env:"OCTOPUS_SERVER_READ_TIMEOUT_SEC" default:"30"`
	WriteTimeoutSec int    `yaml:"write_timeout_sec" env:"OCTOPUS_SERVER_WRITE_TIMEOUT_SEC" default:"30"`
}

type DatabaseConfig struct {
	Driver       string `yaml:"driver" env:"OCTOPUS_DATABASE_DRIVER"`
	DSN          string `yaml:"dsn" env:"OCTOPUS_DATABASE_DSN"`
	MaxOpenConns int    `yaml:"max_open_conns" env:"OCTOPUS_DATABASE_MAX_OPEN_CONNS" default:"50"`
	MaxIdleConns int    `yaml:"max_idle_conns" env:"OCTOPUS_DATABASE_MAX_IDLE_CONNS" default:"10"`
}

type AuthConfig struct {
	// DevUserID 无默认值：生产必须由网关注入 X-Auth-*；只有 config-local 显式配置 dev_user_id。
	DevUserID    string   `yaml:"dev_user_id" env:"OCTOPUS_AUTH_DEV_USER_ID"`
	AdminRoleIDs []string `yaml:"admin_role_ids" env:"OCTOPUS_AUTH_ADMIN_ROLE_IDS"`
}

type EncryptionConfig struct {
	Key     string   `yaml:"key" env:"OCTOPUS_ENCRYPTION_KEY"`
	OldKeys []string `yaml:"old_keys" env:"OCTOPUS_ENCRYPTION_OLD_KEYS"`
}

type BotsConfig struct {
	Dir          string `yaml:"dir" env:"OCTOPUS_BOTS_DIR" default:"./plugins/bots"`
	MaxInstances int    `yaml:"max_instances" env:"OCTOPUS_BOTS_MAX_INSTANCES" default:"4"`
	// MemoryPages 见 pkg/botplugin/wasm/host.go：1024 是 5MiB 附件出站的实测下限
	MemoryPages uint32        `yaml:"memory_pages" env:"OCTOPUS_BOTS_MEMORY_PAGES" default:"1024"`
	CallTimeout time.Duration `yaml:"call_timeout" env:"OCTOPUS_BOTS_CALL_TIMEOUT" default:"30s"`
}

type OutboxConfig struct {
	Interval    time.Duration `yaml:"interval" env:"OCTOPUS_OUTBOX_INTERVAL" default:"1s"`
	BatchSize   int           `yaml:"batch_size" env:"OCTOPUS_OUTBOX_BATCH_SIZE" default:"20"`
	MaxAttempts int           `yaml:"max_attempts" env:"OCTOPUS_OUTBOX_MAX_ATTEMPTS" default:"5"`
	StaleAfter  time.Duration `yaml:"stale_after" env:"OCTOPUS_OUTBOX_STALE_AFTER" default:"5m"`
}

type TelemetryConfig struct {
	MetricsAddr    string `yaml:"metrics_addr" env:"OCTOPUS_TELEMETRY_METRICS_ADDR" default:":9090"`
	TracingEnabled bool   `yaml:"tracing_enabled" env:"OCTOPUS_TELEMETRY_TRACING_ENABLED"`
}

// LogConfig 日志级别（oekit/logx 口径：LOG_LEVEL 环境变量覆盖 YAML log.level）。
type LogConfig struct {
	Level string `yaml:"level" env:"LOG_LEVEL" default:"info"`
}

// Load 按 oekit 约定（etc/config.yaml → etc/config-{env}.yaml）加载配置，
// 严格模式解码（未知键拒载），再以环境变量覆盖 YAML（12-factor），
// 最后做 tag 校验（range/options/require/env 卫生）。
// env 为空时默认 local。
func Load(envs ...string) (*Config, error) {
	env := "local"
	if len(envs) > 0 && strings.TrimSpace(envs[0]) != "" {
		env = strings.TrimSpace(envs[0])
	}
	cfg, err := oekitconfig.LoadBootstrap[Config](env, oekitconfig.WithStrict())
	if err != nil {
		return nil, fmt.Errorf("load config (env=%s): %w", env, err)
	}
	// env 显式设置优先于 YAML（oekit env tag + ApplyEnvOverlay，含显式零值）。
	if err := oekitconfig.ApplyEnvOverlay(cfg); err != nil {
		return nil, fmt.Errorf("load config env overlay: %w", err)
	}
	if err := oekitconfig.ValidateTags(cfg); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}
	return cfg, nil
}

// Location 解析 Timezone 为 *time.Location（无效时返回错误，启动期 fail-fast）。
func (c *Config) Location() (*time.Location, error) {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", c.Timezone, err)
	}
	return loc, nil
}
