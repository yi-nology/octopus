package secretx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	oekitsecretx "github.com/oekit/pkg/secretx"
)

type Cipher struct {
	ring    *oekitsecretx.KeyRing
	version string
}

func NewCipher(primary string, old []string) (*Cipher, error) {
	if primary == "" {
		return nil, fmt.Errorf("encryption key is required")
	}
	olds := make([][]byte, 0, len(old))
	for _, k := range old {
		if k != "" {
			olds = append(olds, derive(k))
		}
	}
	ring, err := oekitsecretx.NewKeyRing(derive(primary), olds...)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(primary))
	return &Cipher{ring: ring, version: hex.EncodeToString(sum[:4])}, nil
}

func derive(s string) []byte {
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
	if err != nil {
		return nil, err
	}
	return []byte(pt), nil
}
