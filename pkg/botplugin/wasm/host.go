package wasm

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/oekit/concurrency/async"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"

	"github.com/yi-nology/octopus/pkg/botplugin"
)

type Options struct {
	MaxInstances     int
	MemoryPages      uint32
	CallTimeout      time.Duration
	AcquireTimeout   time.Duration
	HTTPTimeout      time.Duration
	MaxResponseBytes int64
	Log              *slog.Logger
}

func (o *Options) defaults() {
	if o.MaxInstances <= 0 {
		o.MaxInstances = 4
	}
	if o.MemoryPages == 0 {
		// 1024 pages = 64MiB：5MiB 附件出站的 guest 峰值约为 base64 尺寸的 3x
		// （ABI 拷入 + json 解析 + 输出拷出 ≈ 20MiB+），512（32MiB）会 trap
		// （实测 TestWASMWebhookSendWith5MiBMedia "runtime closed"）。
		o.MemoryPages = 1024
	}
	if o.CallTimeout <= 0 {
		o.CallTimeout = 30 * time.Second
	}
	if o.AcquireTimeout <= 0 {
		o.AcquireTimeout = 5 * time.Second
	}
	if o.HTTPTimeout <= 0 {
		// 长轮询 bot（微信 iLink 服务端 hold 35s）需要比发送更大的出站上限；
		// 每次 guest 调用仍受 receive CallTimeout / send CallTimeout 约束。
		o.HTTPTimeout = 60 * time.Second
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = 8 << 20
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
}

type Host struct {
	runtime    wazero.Runtime
	opts       Options
	plugins    map[string]*plugin
	order      []string
	caps       sync.Map // module name -> networkCaps
	responses  sync.Map // int32 -> responseEntry（按 module 归属隔离，防跨插件读/关句柄）
	kv         sync.Map // "bot\x00key" -> string (state_get/state_set)
	wsMu       sync.Mutex
	ws         map[int32]*wsConn
	wsNext     int32
	nextHandle int32
	mu         sync.Mutex
}

// responseEntry 异步响应句柄：带 owner（guest module 名），句柄只能被创建它的
// 实例读取/关闭——句柄是顺序递增的 int32，不校验归属即可被其他插件枚举读取。
type responseEntry struct {
	owner string
	data  []byte
}

func (h *Host) storeResponse(owner string, data []byte) int32 {
	h.mu.Lock()
	h.nextHandle++
	handle := h.nextHandle
	h.mu.Unlock()
	h.responses.Store(handle, responseEntry{owner: owner, data: data})
	return handle
}

func (h *Host) loadResponseFor(owner string, handle int32) ([]byte, bool) {
	v, ok := h.responses.Load(handle)
	if !ok {
		return nil, false
	}
	e, ok := v.(responseEntry)
	if !ok || e.owner != owner {
		return nil, false
	}
	return e.data, true
}

func (h *Host) deleteResponseFor(owner string, handle int32) {
	v, ok := h.responses.Load(handle)
	if !ok {
		return
	}
	if e, ok := v.(responseEntry); ok && e.owner == owner {
		h.responses.Delete(handle)
	}
}

// dropResponsesByOwner 清理某 guest 实例遗留的响应句柄（实例销毁时防泄漏）。
func (h *Host) dropResponsesByOwner(owner string) {
	h.responses.Range(func(k, v any) bool {
		if e, ok := v.(responseEntry); ok && e.owner == owner {
			h.responses.Delete(k)
		}
		return true
	})
}

func New(ctx context.Context, dir string, opts Options) (*Host, error) {
	opts.defaults()
	entries, err := filepath.Glob(filepath.Join(dir, "*.wasm"))
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no bot plugins found in %s", dir)
	}
	sort.Strings(entries)

	h := &Host{
		runtime: wazero.NewRuntimeWithConfig(ctx,
			wazero.NewRuntimeConfig().WithMemoryLimitPages(opts.MemoryPages).WithCloseOnContextDone(true),
		),
		opts:    opts,
		plugins: map[string]*plugin{},
		ws:      map[int32]*wsConn{},
	}
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, h.runtime); err != nil {
		_ = h.runtime.Close(ctx)
		return nil, err
	}
	if err := h.instantiateHostModule(ctx); err != nil {
		_ = h.runtime.Close(ctx)
		return nil, err
	}
	// 并行加载：每个插件要 读 6-8MB wasm + CompileModule + 每次实例化跑一遍
	// _initialize，串行时 21 个插件在本机实测 25s+（启动期 HTTP 不监听的主因）。
	// 有界并发（上限 GOMAXPROCS）；结果按 entries 下标归位，错误/重复 manifest
	// 判定仍在 wg.Wait 之后按序执行——错误文案与 h.order 保持确定性。
	type loadResult struct {
		p   *plugin
		err error
	}
	results := make([]loadResult, len(entries))
	workers := runtime.GOMAXPROCS(0)
	if workers > len(entries) {
		workers = len(entries)
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, path := range entries {
		i, path := i, path
		sem <- struct{}{} // 先占槽再起 goroutine：并发数不超过缓冲容量
		wg.Add(1)
		async.GoSafe(func() {
			defer wg.Done()
			defer func() { <-sem }()
			data, err := os.ReadFile(path)
			if err != nil {
				results[i] = loadResult{err: err}
				return
			}
			p, err := h.loadPlugin(ctx, path, data)
			results[i] = loadResult{p: p, err: err}
		})
	}
	wg.Wait()

	for i, path := range entries {
		r := results[i]
		if r.err != nil {
			_ = h.Close(ctx)
			return nil, fmt.Errorf("%s: %w", path, r.err)
		}
		if r.p == nil { // async.GoSafe 已收编 panic（栈经 PanicHandler 记录）
			_ = h.Close(ctx)
			return nil, fmt.Errorf("%s: loader panicked", path)
		}
		if _, ok := h.plugins[r.p.manifest.Name]; ok {
			_ = h.Close(ctx)
			return nil, fmt.Errorf("duplicate bot manifest %q", r.p.manifest.Name)
		}
		h.plugins[r.p.manifest.Name] = r.p
		h.order = append(h.order, r.p.manifest.Name)
	}
	sort.Strings(h.order)
	return h, nil
}

func (h *Host) Manifests() []botplugin.Manifest {
	out := make([]botplugin.Manifest, 0, len(h.order))
	for _, name := range h.order {
		// nil slice 归一化为空 slice：JSON 输出 [] 而非 null（前端契约稳定）
		m := h.plugins[name].manifest
		if m.SecretFields == nil {
			m.SecretFields = []string{}
		}
		if m.Capabilities.Network == nil {
			m.Capabilities.Network = []string{}
		}
		out = append(out, m)
	}
	return out
}

func (h *Host) Manifest(name string) (botplugin.Manifest, bool) {
	p, ok := h.plugins[name]
	if !ok {
		return botplugin.Manifest{}, false
	}
	// 与 Manifests() 同口径归一化：JSON 契约稳定为数组
	m := p.manifest
	if m.SecretFields == nil {
		m.SecretFields = []string{}
	}
	if m.Capabilities.Network == nil {
		m.Capabilities.Network = []string{}
	}
	return m, true
}

func (h *Host) Close(ctx context.Context) error {
	h.wsMu.Lock()
	for id, c := range h.ws {
		c.close()
		delete(h.ws, id)
	}
	h.wsMu.Unlock()
	if h.runtime == nil {
		return nil
	}
	return h.runtime.Close(ctx)
}
