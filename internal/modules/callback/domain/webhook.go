// Package domain 出站事件回调（delivery webhook）：投递终态反向通知集成方。
package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// 事件名（与投递状态机对应）。
const (
	EventSendSucceeded = "send.succeeded"
	EventSendFailed    = "send.failed"
	EventSendTest      = "send.test"
)

// Webhook 一条出站回调订阅。
type Webhook struct {
	ID               uint64
	PublicID         string
	OwnerID          string
	URL              string
	Secret           string // HMAC-SHA256 签名密钥（明文仅创建/轮换时返回一次）
	SecretCipher     []byte // 加密存储的密钥
	SecretKeyVersion string
	OnSuccess        bool
	OnFailure        bool
	AllowLoopback    bool
	Enabled          bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Matches 事件是否命中该订阅。
func (w *Webhook) Matches(event string) bool {
	if !w.Enabled || w.URL == "" {
		return false
	}
	switch event {
	case EventSendSucceeded:
		return w.OnSuccess
	case EventSendFailed, EventSendTest:
		return w.OnFailure || event == EventSendTest
	default:
		return false
	}
}

// NewSecret 生成回调签名密钥（whsec_ + 32 hex）。
func NewSecret() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "whsec_" + hex.EncodeToString(b[:])
}

// ValidateConfig 创建/更新校验。
func ValidateConfig(rawURL string, onSuccess, onFailure bool) error {
	if strings.TrimSpace(rawURL) == "" {
		return fmt.Errorf("url is required")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("url must be http(s) with a host")
	}
	if !onSuccess && !onFailure {
		return fmt.Errorf("at least one event (succeeded/failed) must be enabled")
	}
	return nil
}
