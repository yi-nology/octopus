package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTokenCache(t *testing.T) {
	var c tokenCache
	require.Empty(t, c.get()) // 未填充
	c.set("tok", 7200*time.Second)
	require.Equal(t, "tok", c.get())
	// 提前 300s 失效：给一个极短 TTL → 立即过期
	var short tokenCache
	short.set("t2", 100*time.Millisecond)
	time.Sleep(150 * time.Millisecond)
	require.Empty(t, short.get())
}

func TestWechatMPValidate(t *testing.T) {
	require.NoError(t, (&wechatMP{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "template_id": "t", "to_user": "u",
	}))
	require.Error(t, (&wechatMP{}).Validate(nil))
	require.Error(t, (&wechatMP{}).Validate(map[string]any{"app_id": "id"}))
}
