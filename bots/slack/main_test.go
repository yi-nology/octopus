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

func TestSlackSendWebhookMode(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	resp, err := (&slack{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "hi", body["text"])

	require.NoError(t, (&slack{}).Validate(map[string]any{"webhook_url": "https://x"}))
	require.Error(t, (&slack{}).Validate(nil))
	require.Error(t, (&slack{}).Validate(map[string]any{"bot_token": "t"})) // 缺 channel
}

func TestSlackSendTokenMode(t *testing.T) {
	var gotPath string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	orig := slackAPIBase
	slackAPIBase = srv.URL + "/api"
	defer func() { slackAPIBase = orig }()

	_, err := (&slack{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"bot_token": "T", "channel": "C"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, "/api/chat.postMessage", gotPath)
	require.Equal(t, "C", body["channel"])
	require.Equal(t, "hello", body["text"])
}

func TestSlackReceivePollAndFilter(t *testing.T) {
	var oldestQueries []string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth.test":
			_, _ = w.Write([]byte(`{"ok":true,"user_id":"U1"}`))
		case "/api/conversations.history":
			oldest := r.URL.Query().Get("oldest")
			oldestQueries = append(oldestQueries, oldest)
			calls++
			switch calls {
			case 1: // 初始：只取最新一条做游标
				_, _ = w.Write([]byte(`{"ok":true,"messages":[
					{"type":"message","user":"U2","text":"old","ts":"100.000100"}
				]}`))
			case 2: // 增量：mock 未按 oldest 过滤，返回全量，验证客户端侧过滤/排序
				_, _ = w.Write([]byte(`{"ok":true,"messages":[
					{"type":"message","user":"U3","text":"other","ts":"201.000100"},
					{"type":"message","user":"U2","text":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V","ts":"200.000300"},
					{"type":"message","user":"U1","text":"self echo","ts":"200.000200"},
					{"type":"message","bot_id":"B1","text":"bot msg","ts":"200.000100"},
					{"type":"message","subtype":"channel_join","user":"U2","text":"joined","ts":"200.000050"},
					{"type":"message","user":"U2","text":"old","ts":"100.000100"}
				]}`))
			default:
				_, _ = w.Write([]byte(`{"ok":true,"messages":[]}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	orig := slackAPIBase
	slackAPIBase = srv.URL + "/api"
	defer func() { slackAPIBase = orig }()

	sl := &slack{}
	cfg := map[string]any{"bot_token": "T", "channel": "C"}

	msgs, err := sl.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Empty(t, msgs)
	require.Equal(t, "100.000100", sl.lastTS)

	msgs, err = sl.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Len(t, msgs, 2, "only human text messages newer than the cursor")
	require.Equal(t, "U2", msgs[0].FromID)
	require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", msgs[0].Content)
	require.Equal(t, "U3", msgs[1].FromID)
	require.Equal(t, "201.000100", sl.lastTS)

	// 游标透传
	require.Equal(t, []string{"", "100.000100"}, oldestQueries)
	_, err = sl.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Equal(t, "201.000100", oldestQueries[len(oldestQueries)-1])
}

func TestSlackReceiveAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth.test" {
			_, _ = w.Write([]byte(`{"ok":true,"user_id":"U1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":false,"error":"not_in_channel","needed":"channels:history"}`))
	}))
	defer srv.Close()

	orig := slackAPIBase
	slackAPIBase = srv.URL + "/api"
	defer func() { slackAPIBase = orig }()

	_, err := (&slack{}).Receive(context.Background(), bot.ReceiveRequest{
		Config:    map[string]any{"bot_token": "T", "channel": "C"},
		TimeoutMS: 100,
	})
	require.ErrorContains(t, err, "not_in_channel")
}

func TestSlackManifestReceiveRequired(t *testing.T) {
	m := (&slack{}).Manifest()
	require.True(t, m.Capabilities.Receive)
	require.Equal(t, []string{"bot_token", "channel"}, m.ReceiveRequired)
	require.NoError(t, m.Validate())
}

func TestSlackSendMediaTokenMode(t *testing.T) {
	var paths []string
	var uploaded []byte
	var complete map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/files.getUploadURLExternal":
			_, _ = w.Write([]byte(`{"ok":true,"upload_url":"http://` + r.Host + `/storage/upload","file_id":"F123"}`))
		case "/storage/upload":
			uploaded, _ = io.ReadAll(r.Body)
			w.WriteHeader(200)
		case "/api/files.completeUploadExternal":
			_ = json.NewDecoder(r.Body).Decode(&complete)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	orig := slackAPIBase
	slackAPIBase = srv.URL + "/api"
	defer func() { slackAPIBase = orig }()

	raw := []byte("img-bytes")
	resp, err := (&slack{}).Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"bot_token": "T", "channel": "C"},
		Message: bot.Message{
			Content:  "看图",
			Metadata: map[string]any{"media_base64": base64.StdEncoding.EncodeToString(raw), "media_name": "pic.png"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, []string{"/api/files.getUploadURLExternal", "/storage/upload", "/api/files.completeUploadExternal"}, paths)
	require.Equal(t, raw, uploaded)
	require.Equal(t, "C", complete["channel_id"])
	require.Equal(t, "看图", complete["initial_comment"])
	files, _ := complete["files"].([]any)
	require.Len(t, files, 1)
	require.Equal(t, "F123", files[0].(map[string]any)["id"])
}

func TestSlackMediaWebhookOnlyErrors(t *testing.T) {
	_, err := slackSendMedia(context.Background(), "", "C", "hi", []byte("x"), "a.png")
	require.Error(t, err)
	require.Contains(t, err.Error(), "bot_token")
}
