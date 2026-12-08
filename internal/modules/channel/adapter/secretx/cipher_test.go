package secretx

import (
	"testing"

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
