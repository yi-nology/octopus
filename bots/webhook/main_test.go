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
