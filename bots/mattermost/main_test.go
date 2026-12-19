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

func TestMattermostSend(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"id":"p1"}`))
	}))
	defer srv.Close()

	// 带尾斜杠的 server_url 也要拼对
	resp, err := (mattermost{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"server_url": srv.URL + "/", "access_token": "T", "channel_id": "C1"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/api/v4/posts", gotPath)
	require.Equal(t, "Bearer T", gotAuth)
	require.Equal(t, "C1", body["channel_id"])
	require.Equal(t, "hello", body["message"])

	require.NoError(t, (mattermost{}).Validate(map[string]any{"server_url": "u", "access_token": "t", "channel_id": "c"}))
	require.Error(t, (mattermost{}).Validate(nil))
}

func TestMattermostSendUpstreamErrorPassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
	}))
	defer srv.Close()
	resp, err := (mattermost{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"server_url": srv.URL, "access_token": "T", "channel_id": "C1"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode, "engine judges by status")
}
