package wasm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/oekit/concurrency/async"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/yi-nology/octopus/pkg/botplugin"
)

// ErrReceiveUnsupported 表示该通道配置不满足 manifest receive_required
// （如 slack 仅有 webhook_url），manager 应记录后跳过而不是反复重试。
var ErrReceiveUnsupported = errors.New("receive unsupported for this config")

// ReceiveOptions 控制单个 receive 循环的 guest 轮询预算。
type ReceiveOptions struct {
	// Timeout 单次 bot_receive 的长轮询上限；0 = 40s（覆盖 iLink 35s hold）。
	Timeout time.Duration
	// CallTimeout host 侧调用上限；0 = Timeout+10s（guest 必须在此前返回）。
	CallTimeout time.Duration
}

func (o ReceiveOptions) timeout() time.Duration {
	if o.Timeout <= 0 {
		return 40 * time.Second
	}
	return o.Timeout
}

func (o ReceiveOptions) callTimeout(timeout time.Duration) time.Duration {
	if o.CallTimeout > 0 {
		return o.CallTimeout
	}
	return timeout + 10*time.Second
}

// StartReceive 为一个通道启动独占的收消息循环。
//
// guest 实例不进发送池：长轮询游标（update offset / WS 游标）保存在实例内存里，
// 混用会丢消息。handler 同步调用，应快速返回；panic 会被就地 recover 不终止循环。
func (h *Host) StartReceive(ctx context.Context, bot, instanceKey string, cfg map[string]any,
	opts ReceiveOptions, handler func(ctx context.Context, msgs []botplugin.InboundMessage),
) (func(), error) {
	p, ok := h.plugins[bot]
	if !ok {
		return nil, fmt.Errorf("unknown bot %q", bot)
	}
	if !p.manifest.Capabilities.Receive {
		return nil, fmt.Errorf("bot %q does not declare capabilities.receive", bot)
	}
	for _, key := range p.manifest.ReceiveRequired {
		v, ok := cfg[key]
		if !ok || v == nil || v == "" {
			return nil, fmt.Errorf("%w: missing %s", ErrReceiveUnsupported, key)
		}
	}
	inst, err := h.newReceiveInstance(ctx, p, instanceKey)
	if err != nil {
		return nil, err
	}
	if inst.mod.ExportedFunction("bot_receive") == nil {
		h.closeReceiveInstance(inst)
		return nil, fmt.Errorf("bot %q declares receive but does not export bot_receive", bot)
	}

	loopCtx, cancel := context.WithCancel(ctx)
	name := p.manifest.Name
	timeout := opts.timeout()
	callTimeout := opts.callTimeout(timeout)
	done := make(chan struct{})
	async.GoSafeWithContextLabeled(loopCtx, "bot-receive-"+name, func(ctx context.Context) {
		defer close(done)
		h.receiveLoop(ctx, p, inst, instanceKey, cfg, timeout, callTimeout, handler)
	})
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			// 等循环关闭独占实例；handler 卡住时最多等 5s（进程退出兜底）。
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
		})
	}, nil
}

func (h *Host) newReceiveInstance(ctx context.Context, p *plugin, instanceKey string) (*instance, error) {
	seq := p.recvSeq.Add(1)
	name := fmt.Sprintf("%s/receive-%s-%d", p.key, instanceKey, seq)
	mod, err := h.runtime.InstantiateModule(ctx, p.compiled,
		wazero.NewModuleConfig().WithName(name).WithStartFunctions("_initialize"))
	if err != nil {
		return nil, fmt.Errorf("instantiate receive instance: %w", err)
	}
	h.caps.Store(name, capsOf(p.manifest))
	return &instance{mod: mod, name: name}, nil
}

func (h *Host) closeReceiveInstance(inst *instance) {
	if inst == nil || inst.mod == nil {
		return
	}
	h.caps.Delete(inst.name)
	h.closeWSByOwner(inst.name)
	_ = inst.mod.Close(context.Background())
}

func (h *Host) receiveLoop(ctx context.Context, p *plugin, inst *instance, instanceKey string, cfg map[string]any,
	timeout, callTimeout time.Duration, handler func(context.Context, []botplugin.InboundMessage),
) {
	defer func() { h.closeReceiveInstance(inst) }()
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		if inst == nil {
			repl, err := h.newReceiveInstance(ctx, p, instanceKey)
			if err != nil {
				h.opts.Log.Error("bot receive instance recreate failed", "bot", p.manifest.Name, "error", err)
				if !sleepCtx(ctx, backoff) {
					return
				}
				backoff = nextBackoff(backoff, maxBackoff)
				continue
			}
			inst = repl
		}

		msgs, err, fatal := h.receiveOnce(ctx, inst.mod, cfg, timeout, callTimeout)
		if fatal {
			if ctx.Err() != nil {
				return
			}
			receiveCalls.WithLabelValues(p.manifest.Name, "trap").Inc()
			h.opts.Log.Warn("bot receive call failed", "bot", p.manifest.Name, "error", err)
			h.closeReceiveInstance(inst)
			inst = nil
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			receiveCalls.WithLabelValues(p.manifest.Name, "error").Inc()
			h.opts.Log.Warn("bot receive error", "bot", p.manifest.Name, "error", err)
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}
		backoff = time.Second
		if len(msgs) == 0 {
			continue
		}
		receiveCalls.WithLabelValues(p.manifest.Name, "success").Inc()
		receiveMessages.Add(float64(len(msgs)))
		safeHandle(h.opts.Log, ctx, p.manifest.Name, handler, msgs)
	}
}

// receiveOnce 调一次 bot_receive；fatal=true 表示实例已不可用（trap/超时/坏输出）。
func (h *Host) receiveOnce(ctx context.Context, mod api.Module, cfg map[string]any,
	timeout, callTimeout time.Duration,
) (msgs []botplugin.InboundMessage, err error, fatal bool) {
	req, merr := json.Marshal(botplugin.ReceiveRequest{
		Config: cfg, TimeoutMS: timeout.Milliseconds(),
	})
	if merr != nil {
		return nil, merr, false
	}
	raw, callErr := h.callJSONTimeout(ctx, mod, "bot_receive", req, callTimeout)
	if callErr != nil {
		return nil, callErr, true
	}
	if len(raw) == 0 {
		return nil, nil, false
	}
	var resp botplugin.ReceiveResponse
	if uerr := json.Unmarshal(raw, &resp); uerr != nil {
		return nil, uerr, true
	}
	if resp.Error != nil {
		return nil, &CallError{Code: resp.Error.Code, Message: resp.Error.Message}, false
	}
	return resp.Messages, nil, false
}

func safeHandle(log *slog.Logger, ctx context.Context, bot string, handler func(context.Context, []botplugin.InboundMessage),
	msgs []botplugin.InboundMessage,
) {
	defer func() {
		if r := recover(); r != nil {
			receiveCalls.WithLabelValues(bot, "panic").Inc()
			if log != nil {
				log.Warn("bot receive handler panic recovered", "bot", bot, "panic", r)
			}
		}
	}()
	handler(ctx, msgs)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func nextBackoff(cur, max time.Duration) time.Duration {
	next := cur * 2
	if next > max {
		return max
	}
	return next
}
