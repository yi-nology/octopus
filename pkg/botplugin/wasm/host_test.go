package wasm

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewRejectsEmptyDir(t *testing.T) {
	_, err := New(context.Background(), t.TempDir(), Options{MaxInstances: 1})
	require.Error(t, err)
	require.Contains(t, err.Error(), "no bot plugins")
}

func TestCheckURL(t *testing.T) {
	ctx := context.Background()
	pub := networkCaps{public: true}
	both := networkCaps{public: true, loopback: true}
	require.NoError(t, checkURL(ctx, "https://8.8.8.8/hook", false, pub))
	require.Error(t, checkURL(ctx, "http://127.0.0.1:3000", false, pub))
	require.NoError(t, checkURL(ctx, "http://127.0.0.1:3000", true, both))
	require.Error(t, checkURL(ctx, "http://10.0.0.1/x", true, both))
	require.Error(t, checkURL(ctx, "file:///etc/passwd", false, pub))
	require.Error(t, checkURL(ctx, "https://8.8.8.8/x", false, networkCaps{}))
}