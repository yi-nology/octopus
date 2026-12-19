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

func TestMatrixSend(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"event_id":"$e1"}`))
	}))
	defer srv.Close()

	resp, err := (matrix{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"homeserver_url": srv.URL + "/", "access_token": "T", "room_id": "!r1:example.org"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Contains(t, gotPath, "/_matrix/client/v3/rooms/")
	require.Contains(t, gotPath, "/send/m.room.message/")
	require.Equal(t, "Bearer T", gotAuth)
	require.Equal(t, "m.text", body["msgtype"])
	require.Equal(t, "hello", body["body"])
}
