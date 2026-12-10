package wasm

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

// state KV 必须跨实例可见：receive 独占实例写入的回复凭证，发送池实例要能读到。
func TestStateKVAcrossReceiveAndSendInstances(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./tests/fixtures/stateecho", filepath.Join(dir, "stateecho.wasm"))
	h, err := New(context.Background(), dir, Options{
		MaxInstances: 1, CallTimeout: 5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = h.Close(context.Background()) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan botplugin.InboundMessage, 4)
	stop, err := h.StartReceive(ctx, "stateecho", "ch-1", map[string]any{"key": "shared"},
		ReceiveOptions{Timeout: 100 * time.Millisecond},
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
		require.Equal(t, "hello", m.Content)
	case <-time.After(30 * time.Second):
		t.Fatal("receive instance did not deliver")
	}

	res, err := h.Send(ctx, "stateecho", map[string]any{"key": "shared"},
		botplugin.Message{Content: "x"})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)
	require.Equal(t, "token-42", res.Body)

	res, err = h.Send(ctx, "stateecho", map[string]any{"key": "missing"},
		botplugin.Message{Content: "x"})
	require.NoError(t, err)
	require.Equal(t, 404, res.StatusCode)
	require.Equal(t, "miss", res.Body)
}
