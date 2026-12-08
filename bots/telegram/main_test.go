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

func TestTelegramSend(t *testing.T) {
	var path string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	orig := telegramAPIBase
	telegramAPIBase = srv.URL
	defer func() { telegramAPIBase = orig }()

	resp, err := telegram{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"bot_token": "TOKEN", "chat_id": "42"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/botTOKEN/sendMessage", path)
	require.Equal(t, "42", body["chat_id"])
	require.Equal(t, "hi", body["text"])
}

func TestTelegramValidate(t *testing.T) {
	require.NoError(t, telegram{}.Validate(map[string]any{"bot_token": "t", "chat_id": "1"}))
	require.Error(t, telegram{}.Validate(map[string]any{"bot_token": "t"}))
}
