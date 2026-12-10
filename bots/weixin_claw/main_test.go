package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

func TestWeixinClawReceiveSendBridge(t *testing.T) {
	var mu sync.Mutex
	var cursors []string
	var sent map[string]any
	updatesCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ilink/bot/getupdates":
			var req struct {
				GetUpdatesBuf string `json:"get_updates_buf"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			updatesCalls++
			call := updatesCalls
			cursors = append(cursors, req.GetUpdatesBuf)
			mu.Unlock()
			if call == 1 {
				_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"c1","msgs":[
					{"from_user_id":"u1","context_token":"old","item_list":[{"type":1,"text_item":{"text":"old backlog"}}]}
				]}`))
				return
			}
			_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"c2","msgs":[
				{"from_user_id":"u1","to_user_id":"bot","context_token":"tok2","item_list":[{"type":1,"text_item":{"text":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V"}}]},
				{"from_user_id":"u2","context_token":"other","item_list":[{"type":1,"text_item":{"text":"not for us"}}]}
			]}`))
		case "/ilink/bot/sendmessage":
			require.Equal(t, "Bearer TOKEN-BRIDGE", r.Header.Get("Authorization"))
			require.Equal(t, "ilink_bot_token", r.Header.Get("AuthorizationType"))
			require.NotEmpty(t, r.Header.Get("X-WECHAT-UIN"))
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&sent)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ret":0}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	orig := weixinBaseURL
	weixinBaseURL = srv.URL
	defer func() { weixinBaseURL = orig }()

	wx := &weixinClaw{}
	cfg := map[string]any{"bot_token": "TOKEN-BRIDGE", "to_user_id": "u1"}

	// 首批只取游标，不回放 backlog
	msgs, err := wx.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Empty(t, msgs)
	require.Equal(t, "c1", wx.cursor)

	// 增量：只放行配置联系人，并记录 context_token
	msgs, err = wx.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	require.Equal(t, "u1", msgs[0].FromID)
	require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", msgs[0].Content)
	require.Equal(t, "c2", wx.cursor)
	mu.Lock()
	require.Equal(t, []string{"", "c1"}, cursors)
	mu.Unlock()

	// 发送池实例（新对象、无 receive 状态）通过 state KV 取到 context_token
	resp, err := (&weixinClaw{}).Send(context.Background(), bot.SendRequest{
		Config: cfg, Message: bot.Message{Content: "✅ 已确认 会话 01JG8Z3W5V7Q8M9N0P1R2S3T4V"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	mu.Lock()
	defer mu.Unlock()
	msg := sent["msg"].(map[string]any)
	require.Equal(t, "u1", msg["to_user_id"])
	require.Equal(t, "tok2", msg["context_token"])
	items := msg["item_list"].([]any)
	text := items[0].(map[string]any)["text_item"].(map[string]any)["text"]
	require.Contains(t, text, "已确认")
}

func TestWeixinClawSendWithoutContextToken(t *testing.T) {
	wx := &weixinClaw{}
	_, err := wx.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"bot_token": "TOKEN-NONE", "to_user_id": "u-none"},
		Message: bot.Message{Content: "hi"},
	})
	require.ErrorContains(t, err, "context_token")
}

func TestWeixinClawValidate(t *testing.T) {
	require.NoError(t, (&weixinClaw{}).Validate(map[string]any{"bot_token": "t", "to_user_id": "u"}))
	require.Error(t, (&weixinClaw{}).Validate(map[string]any{"bot_token": "t"}))
}
