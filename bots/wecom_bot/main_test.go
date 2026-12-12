package main

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func captureWecom(t *testing.T) (*httptest.Server, *map[string]any) {
	t.Helper()
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &body
}

func TestWecomBotSendText(t *testing.T) {
	srv, body := captureWecom(t)
	resp, err := wecomBot{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL, "msg_type": "text"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "text", (*body)["msgtype"])
	require.Equal(t, "hello", (*body)["text"].(map[string]any)["content"])
}

func TestWecomBotSendMarkdownDefault(t *testing.T) {
	srv, body := captureWecom(t)
	_, err := wecomBot{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: "**bold**"},
	})
	require.NoError(t, err)
	require.Equal(t, "markdown", (*body)["msgtype"])
	require.Equal(t, "**bold**", (*body)["markdown"].(map[string]any)["content"])
}

func TestWecomBotSendImage(t *testing.T) {
	srv, body := captureWecom(t)
	_, err := wecomBot{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL, "msg_type": "image"},
		Message: bot.Message{Content: "raw-image-bytes"},
	})
	require.NoError(t, err)
	img := (*body)["image"].(map[string]any)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("raw-image-bytes")), img["base64"])
	require.Equal(t, "a72dfef770360be37c405a2e4a03688d", img["md5"])
}

func TestWecomBotJSONPassthrough(t *testing.T) {
	srv, body := captureWecom(t)
	in := `{"msgtype":"news","news":{"articles":[{"title":"t","url":"https://example.com","description":"d"}]}}`
	_, err := wecomBot{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL, "msg_type": "text"},
		Message: bot.Message{Content: in},
	})
	require.NoError(t, err)
	require.Equal(t, "news", (*body)["msgtype"])
	require.Len(t, (*body)["news"].(map[string]any)["articles"], 1)
}

func TestWecomBotValidate(t *testing.T) {
	require.NoError(t, (&wecomBot{}).Validate(map[string]any{"webhook_url": "https://qyapi.weixin.qq.com/x"}))
	require.NoError(t, (&wecomBot{}).Validate(map[string]any{"bot_id": "b", "bot_secret": "s"}))
	require.Error(t, (&wecomBot{}).Validate(map[string]any{}))
	require.Error(t, (&wecomBot{}).Validate(map[string]any{"bot_id": "b"}))
}

func TestWecomBotSendMediaImage(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	_, err := wecomBot{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Metadata: map[string]any{
			"media_base64": base64.StdEncoding.EncodeToString([]byte("img")),
		}},
	})
	require.NoError(t, err)
	require.Equal(t, "image", body["msgtype"])
	img := body["image"].(map[string]any)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("img")), img["base64"])
	sum := md5.Sum([]byte("img"))
	require.Equal(t, hex.EncodeToString(sum[:]), img["md5"])
}

func TestWecomBotMediaWithoutWebhookErrors(t *testing.T) {
	_, err := wecomBot{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"bot_id": "b", "bot_secret": "s"},
		Message: bot.Message{Metadata: map[string]any{"media_base64": "aW1n"}},
	})
	require.ErrorContains(t, err, "webhook_url")
}
