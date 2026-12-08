package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

func TestFeishuSendWithSign(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer srv.Close()

	resp, err := feishu{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL, "sign_secret": "s"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "text", body["msg_type"])
	content, _ := body["content"].(map[string]any)
	require.Equal(t, "hello", content["text"])
	ts, _ := body["timestamp"].(string)
	sign, _ := body["sign"].(string)
	require.NotEmpty(t, ts)
	require.Equal(t, feishuSign(ts, "s"), sign)
}

func TestFeishuValidate(t *testing.T) {
	require.NoError(t, feishu{}.Validate(map[string]any{"webhook_url": "https://x"}))
	require.Error(t, feishu{}.Validate(nil))
}
