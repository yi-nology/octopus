package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFeishuAppValidate(t *testing.T) {
	require.NoError(t, (&feishuApp{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "receive_id": "r",
	}))
	require.NoError(t, (&feishuApp{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "receive_id": "r", "receive_id_type": "open_id",
	}))
	require.Error(t, (&feishuApp{}).Validate(nil))
	require.Error(t, (&feishuApp{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "receive_id": "r", "receive_id_type": "bad",
	}))
}

func TestIsFeishuCardJSON(t *testing.T) {
	require.True(t, isFeishuCardJSON(`{"type":"interactive","elements":[]}`))
	require.True(t, isFeishuCardJSON(`{"elements":[{"tag":"div"}]}`))
	require.False(t, isFeishuCardJSON(`{"content":"plain"}`))
	require.False(t, isFeishuCardJSON(`not json`))
}
