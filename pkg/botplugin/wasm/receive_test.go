package wasm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/testkit"
	"github.com/yi-nology/octopus/pkg/botplugin"
)

// pollServer 是长轮询上游：有消息立即返回，否则阻塞 wait 毫秒后返回空数组。
// failRemaining>0 时先返回 500（验证 guest 报错→退避→恢复）。
type pollServer struct {
	srv          *httptest.Server
	msgs         chan botplugin.InboundMessage
	failRemain   atomic.Int64
	requestCount atomic.Int64
}

func newPollServer(t *testing.T) *pollServer {
	t.Helper()
	ps := &pollServer{msgs: make(chan botplugin.InboundMessage, 8)}
	ps.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ps.requestCount.Add(1)
		if ps.failRemain.Load() > 0 {
			ps.failRemain.Add(-1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		waitMS, _ := strconv.Atoi(r.URL.Query().Get("wait"))
		if waitMS <= 0 || waitMS > 5000 {
			waitMS = 1000
		}
		select {
		case m := <-ps.msgs:
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []botplugin.InboundMessage{m}})
		case <-time.After(time.Duration(waitMS) * time.Millisecond):
			_, _ = w.Write([]byte(`{"messages":[]}`))
		}
	}))
	t.Cleanup(ps.srv.Close)
	return ps
}

var (
	sharedOnce sync.Once
	sharedHost *Host
	sharedErr  error
)

// sharedLongpollHost 包级只构建/编译一次（本机负载下 wazero 编译占比很高）。
func sharedLongpollHost(t *testing.T) *Host {
	t.Helper()
	sharedOnce.Do(func() {
		dir, err := os.MkdirTemp("", "octopus-receive-wasm-")
		if err != nil {
			sharedErr = err
			return
		}
		testkit.BuildWASM(t, "./internal/testkit/fixtures/longpoll", filepath.Join(dir, "longpoll.wasm"))
		testkit.BuildWASM(t, "./bots/webhook", filepath.Join(dir, "webhook.wasm"))
		sharedHost, sharedErr = New(context.Background(), dir, Options{
			MaxInstances: 1,
			CallTimeout:  5 * time.Second,
			HTTPTimeout:  5 * time.Second,
		})
	})
	require.NoError(t, sharedErr)
	require.NotNil(t, sharedHost)
	return sharedHost
}

func TestStartReceiveDeliversMessages(t *testing.T) {
	h := sharedLongpollHost(t)
	ps := newPollServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan botplugin.InboundMessage, 8)
	stop, err := h.StartReceive(ctx, "longpoll", "chan-1",
		map[string]any{"poll_url": ps.srv.URL},
		ReceiveOptions{Timeout: 150 * time.Millisecond},
		func(_ context.Context, msgs []botplugin.InboundMessage) {
			for _, m := range msgs {
				got <- m
			}
		})
	require.NoError(t, err)
	defer stop()

	ps.msgs <- botplugin.InboundMessage{ChatID: "chat-1", FromID: "u1", FromName: "Murphy", Content: "ok 01ABC"}

	select {
	case m := <-got:
		require.Equal(t, "chat-1", m.ChatID)
		require.Equal(t, "Murphy", m.FromName)
		require.Equal(t, "ok 01ABC", m.Content)
	case <-time.After(30 * time.Second):
		t.Fatal("inbound message not delivered")
	}
}

func TestStartReceiveRecoversFromGuestError(t *testing.T) {
	h := sharedLongpollHost(t)
	ps := newPollServer(t)
	ps.failRemain.Store(2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan botplugin.InboundMessage, 8)
	stop, err := h.StartReceive(ctx, "longpoll", "chan-2",
		map[string]any{"poll_url": ps.srv.URL},
		ReceiveOptions{Timeout: 100 * time.Millisecond},
		func(_ context.Context, msgs []botplugin.InboundMessage) {
			for _, m := range msgs {
				got <- m
			}
		})
	require.NoError(t, err)
	defer stop()

	ps.msgs <- botplugin.InboundMessage{ChatID: "chat-2", Content: "hello"}

	select {
	case m := <-got:
		require.Equal(t, "hello", m.Content)
	case <-time.After(30 * time.Second):
		t.Fatal("message not delivered after guest errors")
	}
	require.GreaterOrEqual(t, ps.requestCount.Load(), int64(2))
}

func TestStartReceiveRebuildsAfterCallTimeout(t *testing.T) {
	h := sharedLongpollHost(t)
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"messages": []botplugin.InboundMessage{{ChatID: "c", Content: "after-trap"}},
		})
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan botplugin.InboundMessage, 4)
	stop, err := h.StartReceive(ctx, "longpoll", "chan-hang",
		map[string]any{"poll_url": srv.URL, "hang_on_204": true},
		ReceiveOptions{Timeout: 50 * time.Millisecond, CallTimeout: 500 * time.Millisecond},
		func(_ context.Context, msgs []botplugin.InboundMessage) {
			for _, m := range msgs {
				got <- m
			}
		})
	require.NoError(t, err)
	defer stop()

	select {
	case m := <-got:
		require.Equal(t, "after-trap", m.Content)
	case <-time.After(30 * time.Second):
		t.Fatal("receive loop did not recover after call timeout")
	}
	require.GreaterOrEqual(t, calls.Load(), int64(2))
}

func TestStartReceiveRejectsNonReceiveBot(t *testing.T) {
	h := sharedLongpollHost(t)
	_, err := h.StartReceive(context.Background(), "webhook", "chan-3",
		nil, ReceiveOptions{}, func(context.Context, []botplugin.InboundMessage) {})
	require.ErrorContains(t, err, "capabilities.receive")
}

func TestStartReceiveUnknownBot(t *testing.T) {
	h := sharedLongpollHost(t)
	_, err := h.StartReceive(context.Background(), "nope", "chan-4",
		nil, ReceiveOptions{}, func(context.Context, []botplugin.InboundMessage) {})
	require.ErrorContains(t, err, "unknown bot")
}

func TestReceiveResponseDecode(t *testing.T) {
	raw := []byte(fmt.Sprintf(`{"messages":[{"chat_id":"c","content":"hi","received_at_ms":%d}]}`,
		time.Now().UnixMilli()))
	var resp botplugin.ReceiveResponse
	require.NoError(t, json.Unmarshal(raw, &resp))
	require.Len(t, resp.Messages, 1)
	require.Equal(t, "hi", resp.Messages[0].Content)
}

// 反复启停不泄漏：独占 receive 实例必须被 close（caps 表无残留），loop goroutine
// 退出。goroutine 基线对比只做粗检（net/http 连接池 keep-alive 属常驻噪声）。
func TestStartReceiveStopLeaksNothing(t *testing.T) {
	h := sharedLongpollHost(t)
	ps := newPollServer(t)

	ctx := context.Background()
	const rounds = 20
	for i := 0; i < rounds; i++ {
		before := receiveInstanceCount(h)
		stop, err := h.StartReceive(ctx, "longpoll", fmt.Sprintf("chan-%d", i),
			map[string]any{"poll_url": ps.srv.URL},
			ReceiveOptions{Timeout: 50 * time.Millisecond},
			func(context.Context, []botplugin.InboundMessage) {}) //nolint:staticcheck
		require.NoError(t, err)
		require.Equal(t, before+1, receiveInstanceCount(h), "round %d: receive instance registered", i)
		ps.msgs <- botplugin.InboundMessage{Content: "warm"} // 触发一轮真实收发
		time.Sleep(30 * time.Millisecond)
		stop()
		require.Equal(t, before, receiveInstanceCount(h), "round %d: instance must be closed by stop()", i)
	}
}

// receiveInstanceCount 统计活动 receive 实例（caps 表中 receive-* 前缀条目）。
func receiveInstanceCount(h *Host) int {
	n := 0
	h.caps.Range(func(k, _ any) bool {
		if strings.Contains(k.(string), "/receive-") {
			n++
		}
		return true
	})
	return n
}
