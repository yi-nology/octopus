package secretx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	oekitsecretx "github.com/oekit/pkg/secretx"
)

type Cipher struct {
	ring    *oekitsecretx.KeyRing
	legacy  *oekitsecretx.KeyRing // 兼容旧版 32 字节截断/补零派生（仅解密）
	version string
}

func NewCipher(primary string, old []string) (*Cipher, error) {
	if primary == "" {
		return nil, fmt.Errorf("encryption key is required")
	}
	olds := make([][]byte, 0, len(old))
	legacyOlds := make([][]byte, 0, len(old))
	for _, k := range old {
		if k != "" {
			olds = append(olds, derive(k))
			legacyOlds = append(legacyOlds, deriveLegacy(k))
		}
	}
	ring, err := oekitsecretx.NewKeyRing(derive(primary), olds...)
	if err != nil {
		return nil, err
	}
	legacy, err := oekitsecretx.NewKeyRing(deriveLegacy(primary), legacyOlds...)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(primary))
	return &Cipher{ring: ring, legacy: legacy, version: hex.EncodeToString(sum[:4])}, nil
}

// derive 任意长度口令经 SHA-256 拉伸为 32 字节密钥；旧实现直接截断/补零，
// 超过 32 字节前缀相同的密钥会互相解密，这里修正并保留 legacy 解密兼容存量密文。
func derive(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func deriveLegacy(s string) []byte {
	b := make([]byte, 32)
	copy(b, []byte(s))
	return b
}

func (c *Cipher) Encrypt(pt []byte) ([]byte, string, error) {
	if len(pt) == 0 {
		return nil, c.version, nil
	}
	ct, err := c.ring.Seal(pt)
	if err != nil {
		return nil, "", err
	}
	return []byte(ct), c.version, nil
}

func (c *Cipher) Decrypt(ct []byte, _ string) ([]byte, error) {
	if len(ct) == 0 {
		return nil, nil
	}
	pt, err := c.ring.Open(string(ct))
	if err == nil {
		return []byte(pt), nil
	}
	// 旧密文回退 legacy 派生环（新密文仍优先用 SHA-256 环；读到时下次保存自动重封）
	if c.legacy != nil {
		if legacyPT, legacyErr := c.legacy.Open(string(ct)); legacyErr == nil {
			return []byte(legacyPT), nil
		}
	}
	return nil, err
}
