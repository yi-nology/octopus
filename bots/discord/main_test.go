package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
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

func TestDiscordSendMediaWebhook(t *testing.T) {
	var payloadJSON string
	var fileBytes []byte
	var fileCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseMultipartForm(1<<20))
		payloadJSON = r.FormValue("payload_json")
		f, fh, err := r.FormFile("files[0]")
		require.NoError(t, err)
		defer f.Close()
		fileBytes, _ = io.ReadAll(f)
		fileCT = fh.Header.Get("Content-Type")
		w.WriteHeader(204)
	}))
	defer srv.Close()

	resp, err := discord{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{
			Content:  "看图",
			Metadata: map[string]any{"media_base64": base64.StdEncoding.EncodeToString([]byte("img-bytes")), "media_name": "pic.png"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
	require.Equal(t, []byte("img-bytes"), fileBytes)
	require.Equal(t, "application/octet-stream", fileCT)

	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(payloadJSON), &p))
	require.Equal(t, "看图", p["content"])
	atts, _ := p["attachments"].([]any)
	require.Len(t, atts, 1)
	require.Equal(t, "pic.png", atts[0].(map[string]any)["filename"])
}

func TestDiscordSendMediaBotMode(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		require.NoError(t, r.ParseMultipartForm(1<<20))
		require.NotEmpty(t, r.FormValue("payload_json"))
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"id":"m1"}`))
	}))
	defer srv.Close()

	orig := discordAPIBase
	discordAPIBase = srv.URL
	defer func() { discordAPIBase = orig }()

	resp, err := discord{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"bot_token": "T", "channel_id": "C1"},
		Message: bot.Message{
			Content:  "hi",
			Metadata: map[string]any{"media_base64": base64.StdEncoding.EncodeToString([]byte("img"))},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/channels/C1/messages", gotPath) // base 已被测试覆写为 srv.URL
	require.Equal(t, "Bot T", gotAuth)
}
