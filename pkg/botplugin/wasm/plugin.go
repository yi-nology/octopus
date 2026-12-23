package wasm

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/yi-nology/octopus/pkg/botplugin"
)

type plugin struct {
	key      string
	manifest botplugin.Manifest
	compiled wazero.CompiledModule
	pool     chan *instance
	nextID   atomic.Int64
	recvSeq  atomic.Int64
}

type instance struct {
	mod  api.Module
	name string
}

func (h *Host) loadPlugin(ctx context.Context, path string, data []byte) (*plugin, error) {
	compiled, err := h.runtime.CompileModule(ctx, data)
	if err != nil {
		return nil, fmt.Errorf("compile: %w", err)
	}
	key := strings.TrimSuffix(filepath.Base(path), ".wasm")
	p := &plugin{key: key, compiled: compiled, pool: make(chan *instance, h.opts.MaxInstances)}
	first, err := h.newInstance(ctx, p, 0)
	if err != nil {
		return nil, fmt.Errorf("instantiate: %w", err)
	}
	m, err := h.readManifest(ctx, first.mod)
	if err != nil {
		p.pool <- first
		return nil, err
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	p.manifest = m
	h.caps.Store(first.name, capsOf(m))
	p.pool <- first
	for i := 1; i < h.opts.MaxInstances; i++ {
		inst, err := h.newInstance(ctx, p, i)
		if err != nil {
			return nil, err
		}
		h.caps.Store(inst.name, capsOf(m))
		p.pool <- inst
	}
	return p, nil
}

func (h *Host) newInstance(ctx context.Context, p *plugin, idx int) (*instance, error) {
	name := fmt.Sprintf("%s/%d", p.key, idx)
	mod, err := h.runtime.InstantiateModule(ctx, p.compiled,
		wazero.NewModuleConfig().WithName(name).WithStartFunctions("_initialize"))
	if err != nil {
		return nil, err
	}
	return &instance{mod: mod, name: name}, nil
}

func (h *Host) acquire(ctx context.Context, p *plugin) (*instance, error) {
	ctx, cancel := context.WithTimeout(ctx, h.opts.AcquireTimeout)
	defer cancel()
	select {
	case inst := <-p.pool:
		return inst, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (h *Host) release(ctx context.Context, p *plugin, inst *instance, bad bool) {
	if !bad {
		p.pool <- inst
		return
	}
	h.closeWSByOwner(inst.name)
	h.dropResponsesByOwner(inst.name)
	_ = inst.mod.Close(ctx)
	idx := int(p.nextID.Add(1)) + h.opts.MaxInstances
	repl, err := h.newInstance(ctx, p, idx)
	if err != nil {
		h.opts.Log.Error("bot instance refill failed", "bot", p.manifest.Name, "error", err)
		return
	}
	h.caps.Store(repl.name, capsOf(p.manifest))
	p.pool <- repl
}

func (h *Host) readManifest(ctx context.Context, mod api.Module) (botplugin.Manifest, error) {
	// 启动期读 manifest 与发送调用解耦：配置成很小的 CallTimeout（如测试 100ms）
	// 不应让高负载下的首次实例化误判为坏插件。
	timeout := h.opts.CallTimeout
	if timeout < 30*time.Second {
		timeout = 30 * time.Second
	}
	raw, err := h.callJSONTimeout(ctx, mod, "bot_manifest", nil, timeout)
	if err != nil {
		return botplugin.Manifest{}, err
	}
	var m botplugin.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return botplugin.Manifest{}, err
	}
	return m, nil
}

type validateResult struct {
	OK    bool                   `json:"ok"`
	Error *botplugin.PluginError `json:"error"`
}

func (h *Host) Validate(ctx context.Context, name string, cfg map[string]any) (err error) {
	start := time.Now()
	defer func() {
		status := "success"
		if err != nil {
			status = "error"
		}
		botCalls.WithLabelValues(name, "validate", status).Inc()
		botDuration.WithLabelValues(name, "validate").Observe(time.Since(start).Seconds())
	}()
	p, ok := h.plugins[name]
	if !ok {
		return fmt.Errorf("unknown bot %q", name)
	}
	inst, err := h.acquire(ctx, p)
	if err != nil {
		return err
	}
	bad := false
	defer func() { h.release(ctx, p, inst, bad) }()
	raw, err := h.callJSON(ctx, inst.mod, "bot_validate", marshal(cfg))
	if err != nil {
		bad = true
		return err
	}
	var r validateResult
	if err := json.Unmarshal(raw, &r); err != nil {
		bad = true
		return err
	}
	if !r.OK || r.Error != nil {
		code, msg := "invalid_config", "invalid config"
		if r.Error != nil {
			code, msg = r.Error.Code, r.Error.Message
		}
		return &CallError{Code: code, Message: msg}
	}
	return nil
}

func (h *Host) Send(ctx context.Context, name string, cfg map[string]any, msg botplugin.Message) (res botplugin.SendResult, err error) {
	start := time.Now()
	defer func() {
		status := "success"
		if err != nil {
			status = "error"
		}
		botCalls.WithLabelValues(name, "send", status).Inc()
		botDuration.WithLabelValues(name, "send").Observe(time.Since(start).Seconds())
	}()
	p, ok := h.plugins[name]
	if !ok {
		return botplugin.SendResult{}, fmt.Errorf("unknown bot %q", name)
	}
	inst, err := h.acquire(ctx, p)
	if err != nil {
		return botplugin.SendResult{}, err
	}
	bad := false
	defer func() { h.release(ctx, p, inst, bad) }()

	raw, err := h.callJSON(ctx, inst.mod, "bot_send", marshal(botplugin.SendRequest{
		Channel: botplugin.ChannelRef{Type: name}, Config: cfg, Message: msg,
	}))
	if err != nil {
		bad = true
		return botplugin.SendResult{}, err
	}
	var resp botplugin.SendResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		bad = true
		return botplugin.SendResult{}, err
	}
	res = botplugin.SendResult{
		StatusCode: resp.StatusCode, Body: resp.Body,
		RetryAfter: time.Duration(resp.RetryAfterMS) * time.Millisecond,
	}
	if resp.Error != nil {
		return res, &CallError{Code: resp.Error.Code, Message: resp.Error.Message}
	}
	return res, nil
}
