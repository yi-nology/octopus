package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/oekit/logx"
	"github.com/yi-nology/octopus/internal/modules/receive/port"
	"github.com/yi-nology/octopus/pkg/botplugin"
	"github.com/yi-nology/octopus/pkg/botplugin/wasm"
)

type ManagerOptions struct {
	// Interval 通道发现/配置变更轮询间隔；0 = 1 分钟。
	Interval time.Duration
	// Timeout 单次 guest 长轮询预算；0 = 40s（覆盖微信 iLink 35s hold）。
	Timeout time.Duration
}

// Manager 为 receive-capable bot 的每个启用通道维护一个独占收消息循环。
// 启动即 reconcile，此后按 Interval 发现新增/变更/下线的通道。
type Manager struct {
	host    port.Host
	src     port.ChannelSource
	handler port.Handler
	opts    ManagerOptions
	log     logx.Logger

	mu      sync.Mutex
	running map[string]*loop
	// disabled 记录「配置不满足 receive 前置条件」的通道及其版本，避免每轮重试。
	disabled map[string]string
}

type loop struct {
	version string
	typ     string
	stop    func()
}

func NewManager(host port.Host, src port.ChannelSource, handler port.Handler, opts ManagerOptions) *Manager {
	if opts.Interval <= 0 {
		opts.Interval = time.Minute
	}
	return &Manager{
		host: host, src: src, handler: handler, opts: opts,
		log:     logx.Delegating("receive-manager"),
		running: map[string]*loop{}, disabled: map[string]string{},
	}
}

func (m *Manager) Run(ctx context.Context) error {
	m.reconcile(ctx)
	t := time.NewTicker(m.opts.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			m.stopAll()
			return nil
		case <-t.C:
			m.reconcile(ctx)
		}
	}
}

type desired struct {
	channel port.Channel
}

func (m *Manager) reconcile(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	want := map[string]desired{}
	failed := map[string]bool{}
	for _, man := range m.host.Manifests() {
		if !man.Capabilities.Receive {
			continue
		}
		chans, err := m.src.ListReceiveChannels(ctx, man.Name)
		if err != nil {
			if ctx.Err() == nil {
				m.log.Warn("list receive channels failed", "bot", man.Name, "error", err)
			}
			// 通道源读取失败 ≠ 通道下线：本轮不得停掉该 bot 的存量收消息循环
			failed[man.Name] = true
			continue
		}
		for _, ch := range chans {
			want[ch.PublicID] = desired{channel: ch}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(failed) == 0 {
		for id := range m.disabled {
			if _, ok := want[id]; !ok {
				delete(m.disabled, id)
			}
		}
	}
	for id, l := range m.running {
		d, ok := want[id]
		if ok && d.channel.Version == l.version {
			continue
		}
		if !ok && failed[l.typ] {
			continue // 来源查询失败，保留现有循环等待下一轮
		}
		l.stop()
		delete(m.running, id)
		if ok {
			m.log.Info("receive loop restarting (config changed)", "channel", id)
		} else {
			m.log.Info("receive loop stopped", "channel", id)
		}
	}
	for id, d := range want {
		if _, ok := m.running[id]; ok {
			continue
		}
		if v, ok := m.disabled[id]; ok && v == d.channel.Version {
			continue
		}
		ch := d.channel
		stop, err := m.host.StartReceive(ctx, ch.Type, ch.PublicID, ch.Config,
			wasm.ReceiveOptions{Timeout: m.opts.Timeout},
			func(ctx context.Context, msgs []botplugin.InboundMessage) {
				m.handler.HandleInbound(ctx, ch, msgs)
			})
		if err != nil {
			if errors.Is(err, wasm.ErrReceiveUnsupported) {
				m.disabled[id] = ch.Version
				m.log.Info("receive disabled for channel config", "channel", id, "bot", ch.Type, "reason", err)
			} else {
				m.log.Error("receive loop start failed", "channel", id, "bot", ch.Type, "error", err)
			}
			continue
		}
		delete(m.disabled, id)
		m.running[id] = &loop{version: ch.Version, typ: ch.Type, stop: stop}
		m.log.Info("receive loop started", "channel", id, "bot", ch.Type, "owner", ch.OwnerID)
	}
}

func (m *Manager) stopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, l := range m.running {
		l.stop()
		delete(m.running, id)
	}
}

// Running 返回当前活跃循环数（测试/运维观测用）。
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.running)
}
