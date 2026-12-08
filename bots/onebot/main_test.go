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

func TestOneBotGroupSend(t *testing.T) {
	var path, auth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"status":"ok","retcode":0}`))
	}))
	defer srv.Close()

	resp, err := onebot{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{
			"api_base": srv.URL, "access_token": "t", "target_type": "group", "target_id": "123",
		},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/send_group_msg", path)
	require.Equal(t, "Bearer t", auth)
	require.Equal(t, float64(123), body["group_id"])
	require.Equal(t, "hello", body["message"])
}

func TestOneBotPrivateAndValidate(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, err := onebot{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"api_base": srv.URL, "target_type": "private", "target_id": "u1"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, "/send_private_msg", path)

	require.NoError(t, onebot{}.Validate(map[string]any{"api_base": "http://x", "target_id": "1"}))
	require.Error(t, onebot{}.Validate(map[string]any{"api_base": "http://x"}))
	require.Error(t, onebot{}.Validate(map[string]any{"api_base": "http://x", "target_id": "1", "target_type": "bad"}))
}
