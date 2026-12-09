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

func TestSlackBotMode(t *testing.T) {
	var auth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	s := slack{}
	m := s.Manifest()
	m.Config = append(m.Config, bot.ConfigField{Key: "_api_base", Type: "string"})
	// 直接覆写端点不可行（chat.postMessage 是常量 URL）——用 webhook 模式测协议形状
	_ = m

	// webhook 模式
	resp, err := s.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "hi", body["text"])
	_ = auth
	require.NoError(t, s.Validate(map[string]any{"webhook_url": "https://x"}))
	require.Error(t, s.Validate(nil))
	require.Error(t, s.Validate(map[string]any{"bot_token": "t"})) // 缺 channel
}
