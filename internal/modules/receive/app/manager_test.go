package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/receive/port"
	"github.com/yi-nology/octopus/pkg/botplugin"
	"github.com/yi-nology/octopus/pkg/botplugin/wasm"
)

type fakeHost struct {
	manifests []botplugin.Manifest
	mu        sync.Mutex
	starts    []string
	stopped   []string
	reject    map[string]bool // instanceKey → ErrReceiveUnsupported
}

func (f *fakeHost) Manifests() []botplugin.Manifest { return f.manifests }

func (f *fakeHost) StartReceive(_ context.Context, bot, instanceKey string, cfg map[string]any,
	_ wasm.ReceiveOptions, handler func(context.Context, []botplugin.InboundMessage),
) (func(), error) {
	f.mu.Lock()
	f.starts = append(f.starts, bot+"/"+instanceKey)
	rejected := f.reject[instanceKey]
	f.mu.Unlock()
	if rejected {
		return nil, wasm.ErrReceiveUnsupported
	}
	return func() {
		f.mu.Lock()
		f.stopped = append(f.stopped, bot+"/"+instanceKey)
		f.mu.Unlock()
	}, nil
}

type fakeSource struct {
	chans map[string][]port.Channel
	errs  map[string]error
}

func (f *fakeSource) ListReceiveChannels(_ context.Context, typ string) ([]port.Channel, error) {
	if err := f.errs[typ]; err != nil {
		return nil, err
	}
	return f.chans[typ], nil
}

func receiveManifest(name string) botplugin.Manifest {
	return botplugin.Manifest{
		APIVersion: botplugin.APIV1, ABIVersion: 1, Name: name,
		Capabilities: botplugin.Capabilities{Send: true, Receive: true},
	}
}

func TestManagerReconcileStartRestartStop(t *testing.T) {
	host := &fakeHost{manifests: []botplugin.Manifest{
		receiveManifest("telegram"), receiveManifest("webhook"),
	}}
	src := &fakeSource{chans: map[string][]port.Channel{
		"telegram": {{PublicID: "ch1", OwnerID: "u1", Type: "telegram", Version: "v1"}},
	}}
	m := NewManager(host, src, nopHandler{}, ManagerOptions{Interval: time.Hour})
	ctx := context.Background()

	m.reconcile(ctx)
	require.Equal(t, 1, m.Running())
	require.Equal(t, []string{"telegram/ch1"}, host.starts)

	// 无变化：不重启
	m.reconcile(ctx)
	require.Equal(t, []string{"telegram/ch1"}, host.starts)
	require.Empty(t, host.stopped)

	// 配置版本变化：停旧起新
	src.chans["telegram"] = []port.Channel{{PublicID: "ch1", OwnerID: "u1", Type: "telegram", Version: "v2"}}
	m.reconcile(ctx)
	require.Equal(t, 1, m.Running())
	require.Equal(t, []string{"telegram/ch1", "telegram/ch1"}, host.starts)
	require.Equal(t, []string{"telegram/ch1"}, host.stopped)

	// 通道下线：停止
	delete(src.chans, "telegram")
	m.reconcile(ctx)
	require.Equal(t, 0, m.Running())
	require.Len(t, host.stopped, 2)
}

// 通道源瞬态错误不得把存量收消息循环当作"通道下线"停掉。
func TestManagerKeepsLoopsOnTransientListError(t *testing.T) {
	host := &fakeHost{manifests: []botplugin.Manifest{receiveManifest("telegram")}}
	src := &fakeSource{chans: map[string][]port.Channel{
		"telegram": {{PublicID: "ch1", OwnerID: "u1", Type: "telegram", Version: "v1"}},
	}}
	m := NewManager(host, src, nopHandler{}, ManagerOptions{Interval: time.Hour})
	ctx := context.Background()

	m.reconcile(ctx)
	require.Equal(t, 1, m.Running())

	src.errs = map[string]error{"telegram": context.DeadlineExceeded}
	m.reconcile(ctx)
	require.Equal(t, 1, m.Running(), "loop must survive transient list failure")
	require.Empty(t, host.stopped)

	src.errs = nil
	src.chans["telegram"] = []port.Channel{{PublicID: "ch1", OwnerID: "u1", Type: "telegram", Version: "v2"}}
	m.reconcile(ctx)
	require.Equal(t, 1, m.Running())
	require.Len(t, host.stopped, 1, "config change after recovery restarts loop once")
}

func TestManagerRunStopsOnCancel(t *testing.T) {
	host := &fakeHost{manifests: []botplugin.Manifest{receiveManifest("telegram")}}
	src := &fakeSource{chans: map[string][]port.Channel{
		"telegram": {{PublicID: "ch1", OwnerID: "u1", Type: "telegram", Version: "v1"}},
	}}
	m := NewManager(host, src, nopHandler{}, ManagerOptions{Interval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = m.Run(ctx); close(done) }()

	require.Eventually(t, func() bool { return m.Running() == 1 }, 5*time.Second, 10*time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("manager did not stop")
	}
	require.Equal(t, 0, m.Running())
	require.Len(t, host.stopped, 1)
}

func TestManagerSkipsUnsupportedConfigUntilVersionChanges(t *testing.T) {
	host := &fakeHost{
		manifests: []botplugin.Manifest{receiveManifest("slack")},
		reject:    map[string]bool{"ch1": true},
	}
	src := &fakeSource{chans: map[string][]port.Channel{
		"slack": {{PublicID: "ch1", OwnerID: "u1", Type: "slack", Version: "v1"}},
	}}
	m := NewManager(host, src, nopHandler{}, ManagerOptions{Interval: time.Hour})
	ctx := context.Background()

	m.reconcile(ctx)
	require.Equal(t, 0, m.Running())
	require.Equal(t, []string{"slack/ch1"}, host.starts)

	// 同样的不满足配置：不重复尝试（避免日志/实例化抖动）
	m.reconcile(ctx)
	require.Equal(t, []string{"slack/ch1"}, host.starts)

	// 配置变化后重试一次
	src.chans["slack"] = []port.Channel{{PublicID: "ch1", OwnerID: "u1", Type: "slack", Version: "v2"}}
	m.reconcile(ctx)
	require.Equal(t, 0, m.Running())
	require.Len(t, host.starts, 2)

	// 配置补齐后正常启动
	host.mu.Lock()
	host.reject["ch1"] = false
	host.mu.Unlock()
	src.chans["slack"] = []port.Channel{{PublicID: "ch1", OwnerID: "u1", Type: "slack", Version: "v3"}}
	m.reconcile(ctx)
	require.Equal(t, 1, m.Running())
	require.Len(t, host.starts, 3)
}

type nopHandler struct{}

func (nopHandler) HandleInbound(context.Context, port.Channel, []botplugin.InboundMessage) {}
