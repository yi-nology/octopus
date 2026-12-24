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
	case EventSendFailed:
		return w.OnFailure
	case EventSendTest:
		// 测试事件用于探测连通性：至少配置了任一事件开关才命中
		return w.OnSuccess || w.OnFailure
	default:
		return false
	}
}

// NewSecret 生成回调签名密钥（whsec_ + 32 hex）。
func NewSecret() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate webhook secret: %w", err)
	}
	return "whsec_" + hex.EncodeToString(b[:]), nil
}

// ValidateConfig 创建/更新校验。
func ValidateConfig(rawURL string, onSuccess, onFailure bool) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return fmt.Errorf("url is required")
	}
	if len(rawURL) > 2048 || strings.ContainsAny(rawURL, "\r\n\x00") {
		return fmt.Errorf("invalid url")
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

// ValidateSecret 自定义/轮换签名密钥校验（拒绝头部注入与超长密钥）。
func ValidateSecret(secret string) error {
	if len(secret) > 512 || strings.ContainsAny(secret, "\r\n\x00") {
		return fmt.Errorf("invalid secret")
	}
	return nil
}
