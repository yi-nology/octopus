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

func TestSatoriSend(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	resp, err := (satori{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"api_base": srv.URL + "/", "token": "T", "channel_id": "C1"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/message.create", gotPath)
	require.Equal(t, "Bearer T", gotAuth)
	require.Equal(t, "C1", body["channel_id"])
	require.Equal(t, "hello", body["content"])

	require.NoError(t, (satori{}).Validate(map[string]any{"api_base": "u", "token": "t", "channel_id": "c"}))
	require.Error(t, (satori{}).Validate(map[string]any{"api_base": "u"}))
	require.Error(t, (satori{}).Validate(nil))
}
