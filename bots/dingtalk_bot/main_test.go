package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDingTalkSign 签名算法钉子：同参稳定、异参发散、输出为标准 base64(sha256)。
func TestDingTalkSign(t *testing.T) {
	got := dingtalkSign("1700000000000", "SEC123")
	require.Len(t, got, 44)
	require.Equal(t, got, dingtalkSign("1700000000000", "SEC123"))
	require.NotEqual(t, got, dingtalkSign("1700000000001", "SEC123"))
	require.NotEqual(t, got, dingtalkSign("1700000000000", "SEC456"))
}

func TestDingTalkValidate(t *testing.T) {
	require.NoError(t, dingtalk{}.Validate(map[string]any{"access_token": "t"}))
	require.NoError(t, dingtalk{}.Validate(map[string]any{
		"access_token": "t", "msg_type": "markdown",
	}))
	require.Error(t, dingtalk{}.Validate(nil))
	require.Error(t, dingtalk{}.Validate(map[string]any{"access_token": "t", "msg_type": "bad"}))
}
