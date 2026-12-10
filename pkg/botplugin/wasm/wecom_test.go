package wasm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type testWSFrame struct {
	Cmd     string `json:"cmd,omitempty"`
	Headers struct {
		ReqID string `json:"req_id"`
	} `json:"headers"`
	Body json.RawMessage `json:"body,omitempty"`
}

// fakeAIBotServer 模拟企微 AIBot WS：订阅握手 → 推送一条文本回调 → 接收 respond 帧。
func fakeAIBotServer(t *testing.T) (*httptest.Server, <-chan testWSFrame) {
	t.Helper()
	responded := make(chan testWSFrame, 1)
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var f testWSFrame
			if json.Unmarshal(data, &f) != nil {
				continue
			}
			switch f.Cmd {
			case "aibot_subscribe":
				var body struct {
					BotID  string `json:"bot_id"`
					Secret string `json:"secret"`
				}
				require.NoError(t, json.Unmarshal(f.Body, &body))
				require.Equal(t, "b1", body.BotID)
				require.Equal(t, "s1", body.Secret)
				_ = conn.WriteJSON(map[string]any{
					"headers": map[string]string{"req_id": f.Headers.ReqID},
				})
				_ = conn.WriteJSON(map[string]any{
					"cmd":     "aibot_msg_callback",
					"headers": map[string]string{"req_id": "cb-1"},
					"body": map[string]any{
						"msgid": "m1", "chatid": "chat-1", "chattype": "single",
						"from":    map[string]string{"userid": "u1"},
						"msgtype": "text",
						"text":    map[string]string{"content": "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V"},
					},
				})
			case "ping":
				_ = conn.WriteJSON(map[string]any{
					"headers": map[string]string{"req_id": f.Headers.ReqID},
				})
			case "aibot_respond_msg":
				select {
				case responded <- f:
				default:
				}
				_ = conn.WriteJSON(map[string]any{
					"headers": map[string]string{"req_id": f.Headers.ReqID},
				})
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv, responded
}

func TestWecomAIBotWSEndToEnd(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/wecom_bot", filepath.Join(dir, "wecom_bot.wasm"))
	h, err := New(context.Background(), dir, Options{
		MaxInstances: 1, CallTimeout: 10 * time.Second, HTTPTimeout: 10 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = h.Close(context.Background()) })

	srv, responded := fakeAIBotServer(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cfg := map[string]any{"bot_id": "b1", "bot_secret": "s1", "ws_url": wsURL}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan botplugin.InboundMessage, 4)
	stop, err := h.StartReceive(ctx, "wecom_bot", "ch-wecom", cfg,
		ReceiveOptions{Timeout: 3 * time.Second, CallTimeout: 10 * time.Second},
		func(_ context.Context, msgs []botplugin.InboundMessage) {
			for _, m := range msgs {
				select {
				case got <- m:
				default:
				}
			}
		})
	require.NoError(t, err)
	defer stop()

	select {
	case m := <-got:
		require.Equal(t, "chat-1", m.ChatID)
		require.Equal(t, "u1", m.FromID)
		require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", m.Content)
	case <-time.After(60 * time.Second):
		t.Fatal("aibot callback not delivered")
	}

	// 发送池实例通过 state KV 复用 WS handle + 回调 req_id 回复
	res, err := h.Send(ctx, "wecom_bot", cfg, botplugin.Message{Content: "✅ 已确认"})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)

	select {
	case f := <-responded:
		require.Equal(t, "cb-1", f.Headers.ReqID)
		var body struct {
			MsgType  string `json:"msgtype"`
			Markdown struct {
				Content string `json:"content"`
			} `json:"markdown"`
		}
		require.NoError(t, json.Unmarshal(f.Body, &body))
		require.Equal(t, "markdown", body.MsgType)
		require.Equal(t, "✅ 已确认", body.Markdown.Content)
	case <-time.After(30 * time.Second):
		t.Fatal("aibot respond frame not received")
	}
}
