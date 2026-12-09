package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// KeyPrefix 明文 key 的固定前缀。
const KeyPrefix = "ok_"

// prefixLen = len("ok_") + 9 hex。
const prefixLen = 12

// APIKey 集成方凭证：只存 sha256(key)，明文仅创建响应返回一次。
type APIKey struct {
	ID              uint64
	PublicID        string
	OwnerID         string
	Name            string
	KeyHash         string // sha256(full key) hex
	KeyPrefix       string // 前 12 字符，带索引
	RateLimitPerMin int    // 0 = 默认 60
	Enabled         bool
	LastUsedAt      *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// GenerateKey 生成新明文 key（ok_ + 32hex）。
func GenerateKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate key: %w", err)
	}
	return KeyPrefix + hex.EncodeToString(b), nil
}

func HashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func PrefixOf(raw string) string {
	if len(raw) < prefixLen {
		return raw
	}
	return raw[:prefixLen]
}

// NormalizeRate 配额 <=0 用默认 60。
func NormalizeRate(perMin int) int {
	if perMin <= 0 {
		return 60
	}
	return perMin
}
