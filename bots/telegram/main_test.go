package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func TestTelegramSend(t *testing.T) {
	var path string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	orig := telegramAPIBase
	telegramAPIBase = srv.URL
	defer func() { telegramAPIBase = orig }()

	resp, err := telegram{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"bot_token": "TOKEN", "chat_id": "42"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/botTOKEN/sendMessage", path)
	require.Equal(t, "42", body["chat_id"])
	require.Equal(t, "hi", body["text"])
}

func TestTelegramValidate(t *testing.T) {
	require.NoError(t, telegram{}.Validate(map[string]any{"bot_token": "t", "chat_id": "1"}))
	require.Error(t, telegram{}.Validate(map[string]any{"bot_token": "t"}))
}

func TestTelegramReceiveFiltersAndAdvancesOffset(t *testing.T) {
	var lastQuery url.Values
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		lastQuery = r.URL.Query()
		require.Equal(t, "/botTOKEN/getUpdates", r.URL.Path)
		if calls == 1 {
			_, _ = w.Write([]byte(`{"ok":true,"result":[
				{"update_id":10,"message":{"message_id":1,"from":{"id":42,"first_name":"Murphy","username":"murphy"},"chat":{"id":99},"text":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V","date":1700000000}},
				{"update_id":11,"message":{"message_id":2,"from":{"id":7,"is_bot":true,"first_name":"bot"},"chat":{"id":99},"text":"echo","date":1700000001}},
				{"update_id":12,"message":{"message_id":3,"from":{"id":43,"first_name":"Other"},"chat":{"id":100},"text":"other","date":1700000002}}
			]}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
	}))
	defer srv.Close()

	orig := telegramAPIBase
	telegramAPIBase = srv.URL
	defer func() { telegramAPIBase = orig }()

	tg := &telegram{}
	msgs, err := tg.Receive(context.Background(), bot.ReceiveRequest{
		Config: map[string]any{"bot_token": "TOKEN", "chat_id": "99"}, TimeoutMS: 100,
	})
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	require.Equal(t, "99", msgs[0].ChatID)
	require.Equal(t, "42", msgs[0].FromID)
	require.Equal(t, "Murphy", msgs[0].FromName)
	require.Equal(t, int64(1700000000000), msgs[0].ReceivedAtMS)
	require.Equal(t, "1", lastQuery.Get("timeout"))

	// 游标推进到最大 update_id+1，第二轮带上 offset 且不重复投递
	msgs, err = tg.Receive(context.Background(), bot.ReceiveRequest{
		Config: map[string]any{"bot_token": "TOKEN", "chat_id": "99"}, TimeoutMS: 100,
	})
	require.NoError(t, err)
	require.Empty(t, msgs)
	require.Equal(t, "13", lastQuery.Get("offset"))
}

func TestTelegramReceiveAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"description":"Unauthorized"}`))
	}))
	defer srv.Close()

	orig := telegramAPIBase
	telegramAPIBase = srv.URL
	defer func() { telegramAPIBase = orig }()

	_, err := (&telegram{}).Receive(context.Background(), bot.ReceiveRequest{
		Config: map[string]any{"bot_token": "TOKEN", "chat_id": "99"}, TimeoutMS: 100,
	})
	require.ErrorContains(t, err, "Unauthorized")
}

func TestTelegramSendMediaPhoto(t *testing.T) {
	var ctype string
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/botTOKEN/sendPhoto", r.URL.Path)
		ctype = r.Header.Get("Content-Type")
		body, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	orig := telegramAPIBase
	telegramAPIBase = srv.URL
	defer func() { telegramAPIBase = orig }()

	raw := []byte("fake-image-bytes")
	resp, err := (&telegram{}).Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"bot_token": "TOKEN", "chat_id": "42"},
		Message: bot.Message{Content: "", Metadata: map[string]any{
			"media_base64": base64.StdEncoding.EncodeToString(raw),
			"media_name":   "pic.png",
		}},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Contains(t, ctype, "multipart/form-data; boundary=")
	require.Contains(t, string(body), `name="chat_id"`)
	require.Contains(t, string(body), `filename="pic.png"`)
	require.Contains(t, string(body), string(raw), "文件字节必须原样出现在 part 中")
}
