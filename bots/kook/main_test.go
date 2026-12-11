package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func kookConfig() map[string]any {
	return map[string]any{"token": "t", "target_type": "group", "channel_id": "c1"}
}

func TestKookBizErrorIsTerminal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":40001,"message":"invalid token"}`))
	}))
	defer srv.Close()

	orig := kookAPIBase
	kookAPIBase = srv.URL
	defer func() { kookAPIBase = orig }()

	res, err := kook{}.Send(context.Background(), bot.SendRequest{
		Config:  kookConfig(),
		Message: bot.Message{Content: "hi"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid token")
	require.Equal(t, 400, res.StatusCode, "biz rejection must be terminal (non-retryable)")
	require.Contains(t, res.Body, "40001")
}

func TestKookBizSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"message_id":"m1"}}`))
	}))
	defer srv.Close()

	orig := kookAPIBase
	kookAPIBase = srv.URL
	defer func() { kookAPIBase = orig }()

	res, err := kook{}.Send(context.Background(), bot.SendRequest{
		Config:  kookConfig(),
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)
}

func TestKookValidate(t *testing.T) {
	require.NoError(t, kook{}.Validate(kookConfig()))
	require.Error(t, kook{}.Validate(map[string]any{"token": "t"}))
}
