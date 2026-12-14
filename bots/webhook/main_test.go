package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func TestWebhookSendAndSignature(t *testing.T) {
	var got map[string]any
	var sig string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		sig = r.Header.Get("X-Octopus-Signature")
		w.WriteHeader(204)
	}))
	defer srv.Close()

	resp, err := webhook{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"url": srv.URL, "secret": "s"},
		Message: bot.Message{Content: "hi", Format: "text"},
	})
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
	require.Equal(t, "hi", got["content"])
	require.NotEmpty(t, sig)
}

func TestWebhookValidate(t *testing.T) {
	require.NoError(t, webhook{}.Validate(map[string]any{"url": "https://x"}))
	require.Error(t, webhook{}.Validate(nil))
}

func TestWebhookSendMediaPassthrough(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(204)
	}))
	defer srv.Close()

	resp, err := webhook{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"url": srv.URL},
		Message: bot.Message{
			Content: "带附件", Format: "text",
			Metadata: map[string]any{
				"media_base64": "UE5HLXRlc3Q=", "media_name": "pic.png",
				"media_content_type": "image/png",
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
	media, ok := got["media"].(map[string]any)
	require.True(t, ok, "media field should be present")
	require.Equal(t, "pic.png", media["filename"])
	require.Equal(t, "image/png", media["content_type"])
	require.Equal(t, "UE5HLXRlc3Q=", media["base64"])

	// 无 media 时 body 不带 media 字段（兼容既有集成方）
	got = nil
	_, err = webhook{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"url": srv.URL},
		Message: bot.Message{Content: "plain"},
	})
	require.NoError(t, err)
	require.NotContains(t, got, "media")
}
