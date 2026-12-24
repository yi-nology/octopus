package secretx

import (
	"testing"

	oekitsecretx "github.com/oekit/pkg/secretx"
	"github.com/stretchr/testify/require"
)

func TestEncryptDecrypt(t *testing.T) {
	c, err := NewCipher("local-key", nil)
	require.NoError(t, err)

	ct, version, err := c.Encrypt([]byte(`{"token":"s3"}`))
	require.NoError(t, err)
	require.NotEmpty(t, version)
	require.NotEqual(t, `{"token":"s3"}`, string(ct))

	pt, err := c.Decrypt(ct, version)
	require.NoError(t, err)
	require.Equal(t, `{"token":"s3"}`, string(pt))
}

func TestOldKeyDecrypts(t *testing.T) {
	old, err := NewCipher("old-key", nil)
	require.NoError(t, err)
	ct, version, err := old.Encrypt([]byte("secret"))
	require.NoError(t, err)

	cur, err := NewCipher("new-key", []string{"old-key"})
	require.NoError(t, err)
	pt, err := cur.Decrypt(ct, version)
	require.NoError(t, err)
	require.Equal(t, "secret", string(pt))
}

func TestEmptyKeyRejected(t *testing.T) {
	_, err := NewCipher("", nil)
	require.Error(t, err)
}

func TestLongKeysWithSharedPrefixDoNotCollide(t *testing.T) {
	prefix := "0123456789abcdef0123456789abcdef"
	a, err := NewCipher(prefix+"-key-a", nil)
	require.NoError(t, err)
	b, err := NewCipher(prefix+"-key-b", nil)
	require.NoError(t, err)
	ct, v, err := a.Encrypt([]byte("secret"))
	require.NoError(t, err)
	_, err = b.Decrypt(ct, v)
	require.Error(t, err, "distinct long keys must not derive the same 32-byte prefix key")
}

func TestLegacySealedCiphertextStillDecrypts(t *testing.T) {
	legacyRing, err := oekitsecretx.NewKeyRing(deriveLegacy("legacy-passphrase"))
	require.NoError(t, err)
	ct, err := legacyRing.Seal([]byte("secret"))
	require.NoError(t, err)

	c, err := NewCipher("legacy-passphrase", nil)
	require.NoError(t, err)
	pt, err := c.Decrypt([]byte(ct), "")
	require.NoError(t, err)
	require.Equal(t, "secret", string(pt))
}

// 主钥轮换全链路：旧 key 封的存量在换主钥（old_keys 保留旧 key）后，
// 读回仍可解（KeyRing 新→旧试钥）；且再次保存会用新主钥重封（密文变化）。
func TestKeyRotationReencryptsOnSave(t *testing.T) {
	oldC, err := NewCipher("rotate-old", nil)
	require.NoError(t, err)
	ctOld, vOld, err := oldC.Encrypt([]byte(`{"token":"s3"}`))
	require.NoError(t, err)

	cur, err := NewCipher("rotate-new", []string{"rotate-old"})
	require.NoError(t, err)

	// 换钥后存量可读
	pt, err := cur.Decrypt(ctOld, vOld)
	require.NoError(t, err)
	require.Equal(t, `{"token":"s3"}`, string(pt))

	// 保存即重封：明文重新 Encrypt 走新主钥，密文与版本都变
	ctNew, vNew, err := cur.Encrypt(pt)
	require.NoError(t, err)
	require.NotEqual(t, ctOld, ctNew, "ciphertext re-sealed with new primary key")
	require.NotEqual(t, vOld, vNew, "version is the sealing-key fingerprint; reseal with new primary changes it")

	// 重封后旧 cipher 已无法解（旧密钥已不在环外——单密钥 cipher 解新密文失败）
	_, err = oldC.Decrypt(ctNew, vNew)
	require.Error(t, err, "old-key-only cipher must not decrypt new-primary ciphertext")

	// 全量重封完成后收走 old_keys：新 cipher 仅新钥，存量（已重封）不受影响
	final, err := NewCipher("rotate-new", nil)
	require.NoError(t, err)
	pt2, err := final.Decrypt(ctNew, vNew)
	require.NoError(t, err)
	require.Equal(t, `{"token":"s3"}`, string(pt2))
}
