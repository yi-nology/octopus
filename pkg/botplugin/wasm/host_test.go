package wasm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/testkit"
	"github.com/yi-nology/octopus/pkg/botplugin"
)

func buildEcho(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testkit.BuildWASM(t, "./tests/fixtures/echobot", filepath.Join(dir, "echobot.wasm"))
	return dir
}

func TestHostLoadValidateSend(t *testing.T) {
	dir := buildEcho(t)
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	h, err := New(context.Background(), dir, Options{MaxInstances: 2, CallTimeout: 5 * time.Second})
	require.NoError(t, err)
	defer h.Close(context.Background())

	require.Len(t, h.Manifests(), 1)
	require.Equal(t, "echobot", h.Manifests()[0].Name)
	require.NoError(t, h.Validate(context.Background(), "echobot", map[string]any{"url": srv.URL}))
	require.Error(t, h.Validate(context.Background(), "echobot", map[string]any{}))

	res, err := h.Send(context.Background(), "echobot", map[string]any{"url": srv.URL}, botplugin.Message{Content: "hi"})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)
	require.JSONEq(t, `{"content":"hi"}`, got)
}

func TestHostTimeoutReplacesInstance(t *testing.T) {
	dir := buildEcho(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	h, err := New(context.Background(), dir, Options{
		// 高负载下补池实例化可能超过 1s，放宽取池超时避免全量并发跑挂
		MaxInstances: 2, CallTimeout: 100 * time.Millisecond, AcquireTimeout: 10 * time.Second,
	})
	require.NoError(t, err)
	defer h.Close(context.Background())

	_, err = h.Send(context.Background(), "echobot", map[string]any{"url": srv.URL, "spin": float64(1 << 40)},
		botplugin.Message{Content: "slow"})
	require.Error(t, err)

	// 高负载下补池实例 + wasm 调用可能超过短 CallTimeout，重试保证确定性
	var res botplugin.SendResult
	require.Eventually(t, func() bool {
		var err error
		res, err = h.Send(context.Background(), "echobot",
			map[string]any{"url": srv.URL}, botplugin.Message{Content: "fast"})
		return err == nil
	}, 30*time.Second, 200*time.Millisecond)
	require.Equal(t, 200, res.StatusCode)
}

func TestHostRejectsBadPlugin(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.wasm"), []byte("not wasm"), 0o600))
	_, err := New(context.Background(), dir, Options{MaxInstances: 1})
	require.Error(t, err)
}

func TestHostRejectsDuplicateManifest(t *testing.T) {
	src := buildEcho(t)
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join(src, "echobot.wasm"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.wasm"), data, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b.wasm"), data, 0o600))
	_, err = New(context.Background(), dir, Options{MaxInstances: 1})
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate")
}

func TestManifestJSONRoundTrip(t *testing.T) {
	dir := buildEcho(t)
	h, err := New(context.Background(), dir, Options{MaxInstances: 1})
	require.NoError(t, err)
	defer h.Close(context.Background())
	m, ok := h.Manifest("echobot")
	require.True(t, ok)
	raw, _ := json.Marshal(m)
	require.Contains(t, string(raw), `"api_version":"botplugin/v1"`)
	// nil slice 已归一化：JSON 输出 [] 而非 null（前端 Bots 页曾因 null.includes 崩过）
	require.Contains(t, string(raw), `"secret_fields":[]`, "nil slice must serialize as [] not null")
	require.NotNil(t, m.SecretFields)
	require.NotNil(t, m.Capabilities.Network)

	// Manifests() 同口径
	for _, mm := range h.Manifests() {
		b, _ := json.Marshal(mm)
		require.NotContains(t, string(b), `"secret_fields":null`)
		require.NotContains(t, string(b), `"network":null`)
	}
}

func TestHostRejectsLoopbackWithoutCapability(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./tests/fixtures/echopublic", filepath.Join(dir, "echopublic.wasm"))
	h, err := New(context.Background(), dir, Options{MaxInstances: 1, CallTimeout: 5 * time.Second})
	require.NoError(t, err)
	defer h.Close(context.Background())

	_, err = h.Send(context.Background(), "echopublic", map[string]any{"url": "http://127.0.0.1:1/x"},
		botplugin.Message{Content: "denied"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "upstream_error")
}
