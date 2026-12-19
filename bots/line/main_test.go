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

func TestLineSend(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	orig := lineAPIBase
	lineAPIBase = srv.URL
	defer func() { lineAPIBase = orig }()

	resp, err := line{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"channel_access_token": "TK", "target_id": "U1"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/v2/bot/message/push", gotPath)
	require.Equal(t, "Bearer TK", gotAuth)
	require.Equal(t, "U1", body["to"])
	msgs, _ := body["messages"].([]any)
	require.Len(t, msgs, 1)
	require.Equal(t, "text", msgs[0].(map[string]any)["type"])
	require.Equal(t, "hello", msgs[0].(map[string]any)["text"])

	require.NoError(t, line{}.Validate(map[string]any{"channel_access_token": "t", "target_id": "x"}))
	require.Error(t, line{}.Validate(map[string]any{"target_id": "x"}))
	require.Error(t, line{}.Validate(nil))
}

func TestLineSendUpstreamErrorPassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"message":"invalid to"}`))
	}))
	defer srv.Close()
	orig := lineAPIBase
	lineAPIBase = srv.URL
	defer func() { lineAPIBase = orig }()

	resp, err := line{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"channel_access_token": "TK", "target_id": "U1"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err, "transport ok; engine judges by status")
	require.Equal(t, 400, resp.StatusCode, "4xx passes through so engine marks it terminal failure")
}
