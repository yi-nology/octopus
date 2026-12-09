package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDingTalkWorkValidate(t *testing.T) {
	require.NoError(t, (&dingtalkWork{}).Validate(map[string]any{
		"app_key": "k", "app_secret_dt": "s", "agent_id_dt": "a",
	}))
	require.Error(t, (&dingtalkWork{}).Validate(nil))
	require.Error(t, (&dingtalkWork{}).Validate(map[string]any{"app_key": "k"}))
}
