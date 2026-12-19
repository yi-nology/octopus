package botplugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

type APIVersion string

const APIV1 APIVersion = "botplugin/v1"

type Capabilities struct {
	Send    bool `json:"send"`
	Receive bool `json:"receive"`
	Stream  bool `json:"stream"`
	Card    bool `json:"card"`
	Media   bool `json:"media"`
	// Network 不带 omitempty：空也序列化为 []，前端契约稳定为数组（nil→null 曾崩过 Bots 页）
	Network []string `json:"network"`
}

type ConfigField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
	Help     string   `json:"help,omitempty"`
}

type Manifest struct {
	APIVersion   APIVersion    `json:"api_version"`
	ABIVersion   int           `json:"abi_version"`
	Name         string        `json:"name"`
	DisplayName  string        `json:"display_name"`
	Version      string        `json:"version"`
	Description  string        `json:"description"`
	Capabilities Capabilities  `json:"capabilities"`
	Config       []ConfigField `json:"config"`
	SecretFields []string      `json:"secret_fields"`
	// ReceiveRequired 是启用 receive 循环所必需的配置键（双模式 bot：webhook-only
	// 配置不启动收消息，避免无意义的重试）。空 = 任何合法配置都可 receive。
	ReceiveRequired []string `json:"receive_required,omitempty"`
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

func (m Manifest) Validate() error {
	if m.APIVersion != APIV1 {
		return fmt.Errorf("unsupported api_version %q", m.APIVersion)
	}
	if m.ABIVersion != 1 {
		return fmt.Errorf("unsupported abi_version %d", m.ABIVersion)
	}
	if !nameRE.MatchString(m.Name) {
		return fmt.Errorf("invalid bot name %q", m.Name)
	}
	if !m.Capabilities.Send {
		return fmt.Errorf("bot %s must support send", m.Name)
	}
	keys := map[string]bool{}
	for _, f := range m.Config {
		if f.Key == "" {
			return fmt.Errorf("empty config key")
		}
		if keys[f.Key] {
			return fmt.Errorf("duplicate config key %q", f.Key)
		}
		switch f.Type {
		case "string", "password", "number", "boolean", "select", "json":
		default:
			return fmt.Errorf("config field %q has unsupported type %q", f.Key, f.Type)
		}
		keys[f.Key] = true
	}
	for _, s := range m.SecretFields {
		if !keys[s] {
			return fmt.Errorf("secret field %q not in config", s)
		}
	}
	for _, s := range m.ReceiveRequired {
		if !keys[s] {
			return fmt.Errorf("receive_required field %q not in config", s)
		}
	}
	return nil
}

func (m Manifest) ValidateConfig(cfg map[string]any) error {
	for _, f := range m.Config {
		v, ok := cfg[f.Key]
		if !ok || v == nil || v == "" {
			if f.Required {
				return fmt.Errorf("%s is required", f.Key)
			}
			continue
		}
		switch f.Type {
		case "string", "password":
			if _, ok := v.(string); !ok {
				return fmt.Errorf("%s must be string", f.Key)
			}
		case "number":
			switch v.(type) {
			case float64, int, int64, json.Number:
			default:
				return fmt.Errorf("%s must be number", f.Key)
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s must be boolean", f.Key)
			}
		case "select":
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("%s must be string", f.Key)
			}
			found := false
			for _, o := range f.Options {
				if o == s {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("%s must be one of %v", f.Key, f.Options)
			}
		case "json":
			switch v.(type) {
			case map[string]any, []any, string:
			default:
				return fmt.Errorf("%s must be a JSON object, array or string", f.Key)
			}
		}
	}
	return nil
}

func (m Manifest) IsSecret(key string) bool {
	for _, s := range m.SecretFields {
		if s == key {
			return true
		}
	}
	return false
}

type Message struct {
	Content  string         `json:"content"`
	Format   string         `json:"format,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

type ChannelRef struct {
	PublicID string `json:"public_id,omitempty"`
	Type     string `json:"type"`
}

type SendRequest struct {
	Channel ChannelRef     `json:"channel"`
	Config  map[string]any `json:"config"`
	Message Message        `json:"message"`
}

type SendResponse struct {
	StatusCode   int          `json:"status_code"`
	Body         string       `json:"body,omitempty"`
	RetryAfterMS int64        `json:"retry_after_ms,omitempty"`
	Error        *PluginError `json:"error"`
}

type SendResult struct {
	StatusCode   int           `json:"status_code"`
	Body         string        `json:"body,omitempty"`
	RetryAfter   time.Duration `json:"-"`
	RetryAfterMS int64         `json:"retry_after_ms,omitempty"`
}

type PluginError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ReceiveRequest 是 bot_receive 的入参：每次调用都带完整配置（通道配置热更即时生效）。
type ReceiveRequest struct {
	Config    map[string]any `json:"config"`
	TimeoutMS int64          `json:"timeout_ms"`
}

// InboundMessage 是 receive ABI 的一条入站消息（guest → host）。
type InboundMessage struct {
	ChatID       string `json:"chat_id,omitempty"`
	FromID       string `json:"from_id,omitempty"`
	FromName     string `json:"from_name,omitempty"`
	Content      string `json:"content"`
	Raw          string `json:"raw,omitempty"`
	ReceivedAtMS int64  `json:"received_at_ms,omitempty"`
}

// ReceiveResponse 是 bot_receive 的返回值：error 非空表示本次拉取失败（可退避重试）。
type ReceiveResponse struct {
	Messages []InboundMessage `json:"messages,omitempty"`
	Error    *PluginError     `json:"error,omitempty"`
}
