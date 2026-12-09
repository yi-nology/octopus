package keyedlimiter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAllowAndRetryAfter(t *testing.T) {
	r := New[string](2, 120, WithMaxEntries(3, 30), WithIdleTTL(time.Minute))
	for i := 0; i < 2; i++ {
		_, ok := r.AllowWithRetryAfter("k", 0)
		require.True(t, ok)
	}
	_, ok := r.AllowWithRetryAfter("k", 0)
	require.False(t, ok)

	// 独立 key 正常
	_, ok = r.AllowWithRetryAfter("other", 60)
	require.True(t, ok)

	// 表满：3 个 key 后新 key 拒绝并给建议值
	for _, k := range []string{"a", "b"} {
		_, _ = r.AllowWithRetryAfter(k, 0)
	}
	_, ok = r.AllowWithRetryAfter("flooded", 0)
	require.False(t, ok)

	// 自定义速率
	r2 := New[string](1, 60)
	_, ok = r2.AllowWithRetryAfter("k", 3600)
	require.True(t, ok)
	r2.Reset()
	_, ok = r2.AllowWithRetryAfter("k", 3600)
	require.True(t, ok)
}
