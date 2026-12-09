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

func TestDiscordWebhookJSONPassthrough(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(204)
	}))
	defer srv.Close()

	resp, err := discord{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: `{"content":"hello","embeds":[{"title":"t"}]}`},
	})
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
	require.Equal(t, "hello", body["content"])
	require.NotEmpty(t, body["embeds"])

	require.NoError(t, discord{}.Validate(map[string]any{"bot_token": "t", "channel_id": "c"}))
	require.Error(t, discord{}.Validate(nil))
}

func TestDiscordPlainText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}))
	defer srv.Close()
	resp, err := discord{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: "plain"},
	})
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
}
