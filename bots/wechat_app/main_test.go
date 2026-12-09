package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWechatAppValidate(t *testing.T) {
	require.NoError(t, (&wechatApp{}).Validate(map[string]any{
		"corp_id": "c", "secret": "s", "agent_id": "a",
	}))
	require.NoError(t, (&wechatApp{}).Validate(map[string]any{
		"corp_id": "c", "secret": "s", "agent_id": "a", "msg_type": "markdown",
	}))
	require.Error(t, (&wechatApp{}).Validate(nil))
	require.Error(t, (&wechatApp{}).Validate(map[string]any{
		"corp_id": "c", "secret": "s", "agent_id": "a", "msg_type": "bad",
	}))
}
