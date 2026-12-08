# octopus-v2 P0 Plan 2 — WASM Bot Runtime + SDK + 4 Bots

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 Plan 1 的静态 manifest catalog + fake notifier 换成真正的 WASM bot 运行时：wazero 加载、实例池、ABI v1、host HTTP、Go SDK、4 个内置 bot（webhook / feishu_bot / telegram / onebot），并接回 `channel` / `delivery` 端口。

**Architecture:** `pkg/botplugin/wasm` 是纯 host 运行时（不依赖 `internal/modules`）；`sdk/go/botplugin` 是插件侧 SDK；`bots/*` 是独立 `package main`，只 import SDK；`internal/modules/*/adapter/wasm` 把 host 包成 Plan 1 的 `BotCatalog` / `Notifier`。

**Tech Stack:** Go 1.26.12 · `GOOS=wasip1 GOARCH=wasm -buildmode=c-shared` · `//go:wasmexport` / `//go:wasmimport` · wazero v1.12.0 · Plan 1 的 domain/ports。

**Spec:** `docs/superpowers/specs/2026-12-09-octopus-v2-p0-design.md` §8

**Depends on:** Plan 1 tasks 1–12 完成（`pkg/botplugin` 类型、`channel/port.BotCatalog`、`delivery/port.Notifier`、组合根）。

## Global Constraints

- 插件二进制不 import `internal/...`；只 import `sdk/go/botplugin` + 标准库。
- 插件不得使用 `net/http`、`os`、`syscall`；所有出站走 SDK `HTTPDo`（host import）。
- Host 只允许 `http/https`；`allow_loopback=true` 必须同时满足 manifest `network` 含 `loopback`；私网/链路本地/未指定地址一律拒绝。
- 响应体上限 8MiB；调用超时默认 30s；不自动重试。
- 启动加载失败 fail-fast；重复 manifest name 失败；坏 `.wasm` 失败。
- 每个 task 结束 `go test ./...` 通过并 commit；WASM 构建单独验证。

---

## File Map

| 路径 | 责任 |
|---|---|
| `pkg/botplugin/types.go` | 追加 `SendRequest/ChannelRef/SendResponse` |
| `pkg/botplugin/wasm/host.go` | `Host` 公共 API、runtime 生命周期 |
| `pkg/botplugin/wasm/plugin.go` | 单插件加载、manifest、实例池、调用 |
| `pkg/botplugin/wasm/abi.go` | `(ptr<<32\|len)` 编解码、guest 内存读写 |
| `pkg/botplugin/wasm/httphost.go` | `octopus.http_request` 等 host imports、handle 表 |
| `pkg/botplugin/wasm/guard.go` | URL/SSRF 校验 |
| `pkg/botplugin/wasm/errors.go` | 负错误码、`CallError` |
| `sdk/go/botplugin/serve.go` | `Bot` 接口、`Serve`、native/wasm 共用 |
| `sdk/go/botplugin/abi_wasm.go` | 5 个 `//go:wasmexport` 导出 |
| `sdk/go/botplugin/abi_native.go` | native 构建的 `Serve` no-op |
| `sdk/go/botplugin/http_wasm.go` | `HTTPDo` + `Log`/`Now` 走 host import |
| `sdk/go/botplugin/http_native.go` | `HTTPDo` 走 `net/http`，`Log` no-op（测试） |
| `bots/webhook/main.go` | webhook bot |
| `bots/feishu_bot/main.go` | 飞书群机器人 bot |
| `bots/telegram/main.go` | Telegram bot |
| `bots/onebot/main.go` | OneBot v11 bot |
| `internal/modules/channel/adapter/wasm/catalog.go` | `BotCatalog` 适配 |
| `internal/modules/delivery/adapter/wasm/notifier.go` | `Notifier` 适配 |
| `script/build_bots.sh` | 4 个 `.wasm` 构建 |
| `tests/fixtures/echobot/main.go` | host 测试插件 |
| `pkg/botplugin/wasm/host_test.go` | 加载/校验/发送/超时/坏插件 |
| `tests/e2e/wasm_send_test.go` | OneBot 端到端 |

---

### Task 1: Shared ABI types + host skeleton + pool

**Files:** `pkg/botplugin/types.go`（追加）, `pkg/botplugin/wasm/{host.go,plugin.go,abi.go,errors.go}`, `pkg/botplugin/wasm/host_test.go`（先建空壳）, `internal/testkit/wasm.go`.

**Interfaces:** `wasm.New(ctx, dir, Options) (*Host, error)`；`Host.Send/Validate/Manifests/Manifest/Close`；`botplugin.SendRequest/SendResponse`。

- [ ] **Step 1: Extend shared types**

`pkg/botplugin/types.go` 追加：
```go
type ChannelRef struct {
	PublicID string `json:"public_id,omitempty"`
	Type     string `json:"type"`
}

type SendRequest struct {
	Channel ChannelRef    `json:"channel"`
	Config  map[string]any `json:"config"`
	Message Message        `json:"message"`
}

type SendResponse struct {
	StatusCode   int          `json:"status_code"`
	Body         string       `json:"body,omitempty"`
	RetryAfterMS int64        `json:"retry_after_ms,omitempty"`
	Error        *PluginError `json:"error"`
}
```

- [ ] **Step 2: Write host test skeleton**

`pkg/botplugin/wasm/host_test.go`:
```go
package wasm

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewRejectsEmptyDir(t *testing.T) {
	_, err := New(context.Background(), t.TempDir(), Options{MaxInstances: 1})
	require.Error(t, err)
}
```
Run: `go test ./pkg/botplugin/wasm -run TestNewRejectsEmptyDir -v` → FAIL undefined `New`.

- [ ] **Step 3: Implement host lifecycle**

`host.go`:
```go
package wasm

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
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
	if o.MaxInstances <= 0 { o.MaxInstances = 4 }
	if o.MemoryPages == 0 { o.MemoryPages = 512 }
	if o.CallTimeout == 0 { o.CallTimeout = 30 * time.Second }
	if o.AcquireTimeout == 0 { o.AcquireTimeout = 5 * time.Second }
	if o.HTTPTimeout == 0 { o.HTTPTimeout = 30 * time.Second }
	if o.MaxResponseBytes == 0 { o.MaxResponseBytes = 8 << 20 }
	if o.Log == nil { o.Log = slog.Default() }
}

type Host struct {
	runtime   wazero.Runtime
	opts      Options
	plugins   map[string]*plugin
	order     []string
	caps      sync.Map // module name -> capabilities
	responses sync.Map // int32 -> []byte
	nextHandle int32
	mu        sync.Mutex
}

func New(ctx context.Context, dir string, opts Options) (*Host, error) {
	opts.defaults()
	entries, err := filepath.Glob(filepath.Join(dir, "*.wasm"))
	if err != nil { return nil, err }
	if len(entries) == 0 { return nil, fmt.Errorf("no bot plugins found in %s", dir) }
	sort.Strings(entries)

	h := &Host{runtime: wazero.NewRuntimeWithConfig(ctx,
		wazero.NewRuntimeConfig().WithMemoryLimitPages(opts.MemoryPages).WithCloseOnContextDone(true),
	), opts: opts, plugins: map[string]*plugin{}}
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, h.runtime); err != nil {
		_ = h.runtime.Close(ctx); return nil, err
	}
	if err := h.instantiateHostModule(ctx); err != nil {
		_ = h.runtime.Close(ctx); return nil, err
	}
	for _, path := range entries {
		data, err := os.ReadFile(path)
		if err != nil { h.Close(ctx); return nil, err }
		p, err := h.loadPlugin(ctx, path, data)
		if err != nil { h.Close(ctx); return nil, fmt.Errorf("%s: %w", path, err) }
		if _, ok := h.plugins[p.manifest.Name]; ok {
			h.Close(ctx); return nil, fmt.Errorf("duplicate bot manifest %q", p.manifest.Name)
		}
		h.plugins[p.manifest.Name] = p
		h.order = append(h.order, p.manifest.Name)
	}
	sort.Strings(h.order)
	return h, nil
}

func (h *Host) Manifests() []botplugin.Manifest {
	out := make([]botplugin.Manifest, 0, len(h.order))
	for _, name := range h.order { out = append(out, h.plugins[name].manifest) }
	return out
}
func (h *Host) Manifest(name string) (botplugin.Manifest, bool) {
	p, ok := h.plugins[name]; if !ok { return botplugin.Manifest{}, false }
	return p.manifest, true
}
func (h *Host) Close(ctx context.Context) error {
	if h.runtime == nil { return nil }
	return h.runtime.Close(ctx)
}
```

- [ ] **Step 4: Implement plugin loader/pool/call core**

`plugin.go`：
```go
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
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type plugin struct {
	key      string // 文件名 stem，manifest 读取前也必须唯一
	manifest botplugin.Manifest
	compiled wazero.CompiledModule
	pool     chan *instance
	nextID   atomic.Int64
}

type instance struct {
	mod  api.Module
	name string
}

func (h *Host) loadPlugin(ctx context.Context, path string, data []byte) (*plugin, error) {
	compiled, err := h.runtime.CompileModule(ctx, data)
	if err != nil { return nil, fmt.Errorf("compile: %w", err) }
	key := strings.TrimSuffix(filepath.Base(path), ".wasm")
	p := &plugin{key: key, compiled: compiled, pool: make(chan *instance, h.opts.MaxInstances)}
	first, err := h.newInstance(ctx, p, 0)
	if err != nil { return nil, fmt.Errorf("instantiate: %w", err) }
	m, err := h.readManifest(ctx, first.mod)
	if err != nil { p.pool <- first; return nil, err }
	if err := m.Validate(); err != nil { return nil, err }
	p.manifest = m
	h.caps.Store(first.name, capsOf(m))
	p.pool <- first
	for i := 1; i < h.opts.MaxInstances; i++ {
		inst, err := h.newInstance(ctx, p, i)
		if err != nil { return nil, err }
		h.caps.Store(inst.name, capsOf(m))
		p.pool <- inst
	}
	return p, nil
}

func (h *Host) newInstance(ctx context.Context, p *plugin, idx int) (*instance, error) {
	name := fmt.Sprintf("%s/%d", p.key, idx)
	mod, err := h.runtime.InstantiateModule(ctx, p.compiled,
		wazero.NewModuleConfig().WithName(name).WithStartFunctions("_initialize"))
	if err != nil { return nil, err }
	return &instance{mod: mod, name: name}, nil
}

func (h *Host) acquire(ctx context.Context, p *plugin) (*instance, error) {
	ctx, cancel := context.WithTimeout(ctx, h.opts.AcquireTimeout)
	defer cancel()
	select {
	case inst := <-p.pool: return inst, nil
	case <-ctx.Done(): return nil, ctx.Err()
	}
}

func (h *Host) release(ctx context.Context, p *plugin, inst *instance, bad bool) {
	if !bad { p.pool <- inst; return }
	_ = inst.mod.Close(ctx)
	idx := int(p.nextID.Add(1)) + h.opts.MaxInstances
	repl, err := h.newInstance(ctx, p, idx)
	if err != nil { h.opts.Log.Error("bot instance refill failed", "bot", p.manifest.Name, "error", err); return }
	h.caps.Store(repl.name, capsOf(p.manifest))
	p.pool <- repl
}

func (h *Host) readManifest(ctx context.Context, mod api.Module) (botplugin.Manifest, error) {
	raw, err := h.callJSON(ctx, mod, "bot_manifest", nil)
	if err != nil { return botplugin.Manifest{}, err }
	var m botplugin.Manifest
	if err := json.Unmarshal(raw, &m); err != nil { return botplugin.Manifest{}, err }
	return m, nil
}

type validateResult struct {
	OK    bool               `json:"ok"`
	Error *botplugin.PluginError `json:"error"`
}

func (h *Host) Validate(ctx context.Context, name string, cfg map[string]any) error {
	p, ok := h.plugins[name]
	if !ok { return fmt.Errorf("unknown bot %q", name) }
	inst, err := h.acquire(ctx, p)
	if err != nil { return err }
	bad := false
	defer func() { h.release(ctx, p, inst, bad) }()
	raw, err := h.callJSON(ctx, inst.mod, "bot_validate", marshal(cfg))
	if err != nil { bad = true; return err }
	var r validateResult
	if err := json.Unmarshal(raw, &r); err != nil { bad = true; return err }
	if !r.OK || r.Error != nil {
		code, msg := "invalid_config", "invalid config"
		if r.Error != nil { code, msg = r.Error.Code, r.Error.Message }
		return &CallError{Code: code, Message: msg}
	}
	return nil
}

func (h *Host) Send(ctx context.Context, name string, cfg map[string]any, msg botplugin.Message) (botplugin.SendResult, error) {
	p, ok := h.plugins[name]
	if !ok { return botplugin.SendResult{}, fmt.Errorf("unknown bot %q", name) }
	inst, err := h.acquire(ctx, p)
	if err != nil { return botplugin.SendResult{}, err }
	bad := false
	defer func() { h.release(ctx, p, inst, bad) }()

	raw, err := h.callJSON(ctx, inst.mod, "bot_send", marshal(botplugin.SendRequest{
		Channel: botplugin.ChannelRef{Type: name}, Config: cfg, Message: msg,
	}))
	if err != nil { bad = true; return botplugin.SendResult{}, err }
	var resp botplugin.SendResponse
	if err := json.Unmarshal(raw, &resp); err != nil { bad = true; return botplugin.SendResult{}, err }
	out := botplugin.SendResult{
		StatusCode: resp.StatusCode, Body: resp.Body,
		RetryAfter: time.Duration(resp.RetryAfterMS) * time.Millisecond,
	}
	if resp.Error != nil {
		return out, &CallError{Code: resp.Error.Code, Message: resp.Error.Message}
	}
	return out, nil
}
```

- [ ] **Step 5: Implement ABI memory helpers**

`abi.go`:
```go
package wasm

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tetratelabs/wazero/api"
)

func decodeReturn(v uint64) (ptr, size uint32) {
	return uint32(v >> 32), uint32(v)
}

func (h *Host) callJSON(ctx context.Context, mod api.Module, fn string, payload []byte) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, h.opts.CallTimeout)
	defer cancel()

	alloc := mod.ExportedFunction("bot_alloc")
	free := mod.ExportedFunction("bot_free")
	fnRef := mod.ExportedFunction(fn)
	if alloc == nil || free == nil || fnRef == nil { return nil, fmt.Errorf("missing export %s", fn) }

	var args []uint64
	if payload != nil {
		res, err := alloc.Call(cctx, uint64(len(payload)))
		if err != nil { return nil, err }
		ptr := uint32(res[0])
		if ptr == 0 && len(payload) > 0 { return nil, fmt.Errorf("bot_alloc returned 0") }
		if !mod.Memory().Write(ptr, payload) { return nil, fmt.Errorf("guest memory write failed") }
		defer func() { _, _ = free.Call(context.Background(), uint64(ptr), uint64(len(payload))) }()
		args = []uint64{uint64(ptr), uint64(len(payload))}
	}
	out, err := fnRef.Call(cctx, args...)
	if err != nil { return nil, err }
	if len(out) == 0 { return nil, fmt.Errorf("%s returned no value", fn) }
	ptr, size := decodeReturn(out[0])
	if size == 0 { return nil, nil }
	buf, ok := mod.Memory().Read(ptr, size)
	if !ok { return nil, fmt.Errorf("guest memory read failed") }
	cp := append([]byte(nil), buf...)
	_, _ = free.Call(context.Background(), uint64(ptr), uint64(size))
	return cp, nil
}

func marshal(v any) []byte { b, _ := json.Marshal(v); return b }
```

- [ ] **Step 6: Implement errors + host imports stub**

`errors.go`:
```go
package wasm

import "fmt"

const (
	errBadArgs     int32 = -1
	errNetwork     int32 = -2
	errSSRF        int32 = -3
	errTimeout     int32 = -4
	errTooLarge    int32 = -5
)

type CallError struct {
	Code    string
	Message string
}
func (e *CallError) Error() string { return fmt.Sprintf("bot %s: %s", e.Code, e.Message) }
```

`host.go` needs `instantiateHostModule`; put a stub in `httphost.go` now，Task 2 替换为真实实现：
```go
func (h *Host) instantiateHostModule(ctx context.Context) error { return nil }
```
- `plugin.key` 用文件名 stem：manifest 读取前首实例名就已经唯一（`webhook/0`），host capability 表不会在不同插件间串。

- [ ] **Step 7: Run test and commit**

`go test ./pkg/botplugin/wasm -run TestNewRejectsEmptyDir -v`
```bash
git add pkg/botplugin
git commit -m "feat(botplugin): wasm host lifecycle, plugin pool and ABI memory helpers"
```

---

### Task 2: Host HTTP imports + SSRF + handles

**Files:** `pkg/botplugin/wasm/httphost.go`, `pkg/botplugin/wasm/guard.go`, `pkg/botplugin/wasm/guard_test.go`, `pkg/botplugin/wasm/host.go`（replace stub）.

**Interfaces:** host module `octopus` exports `http_request/http_response_len/http_response_read/http_response_close/log/now_ms`；`checkURL`。

- [ ] **Step 1: Write guard tests**

```go
func TestCheckURL(t *testing.T) {
	ctx := context.Background()
	pub := networkCaps{public: true}
	both := networkCaps{public: true, loopback: true}
	require.NoError(t, checkURL(ctx, "https://8.8.8.8/hook", false, pub))
	require.Error(t, checkURL(ctx, "http://127.0.0.1:3000", false, pub))
	require.NoError(t, checkURL(ctx, "http://127.0.0.1:3000", true, both))
	require.Error(t, checkURL(ctx, "http://10.0.0.1/x", true, both))
	require.Error(t, checkURL(ctx, "file:///etc/passwd", false, pub))
	require.Error(t, checkURL(ctx, "https://8.8.8.8/x", false, networkCaps{}))
}
```
- DNS `example.com` may resolve in CI; if no network, `checkURL` lookup fails. To avoid nondeterminism, use `https://example.com` with resolver? Unit test should use `httptest`? Use `https://93.184.216.34/hook` (public IP literal) to avoid DNS. But 93.184.216.34 might be deprecated; still public. Use `https://1.1.1.1/hook`. `checkURL` sees public IP. Better use `https://8.8.8.8/hook`. Test public no DNS.
- `example.com` lookup might work; but offline CI. Use IP.

- [ ] **Step 2: Implement guard**

`guard.go`:
```go
package wasm

import (
	"context"
	"fmt"
	"net"
	"net/url"

	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type networkCaps struct {
	public   bool
	loopback bool
}

func capsOf(m botplugin.Manifest) networkCaps {
	var c networkCaps
	for _, n := range m.Capabilities.Network {
		switch n {
		case "public": c.public = true
		case "loopback": c.loopback = true
		}
	}
	return c
}

func checkURL(ctx context.Context, raw string, allowLoopback bool, caps networkCaps) error {
	u, err := url.Parse(raw)
	if err != nil { return err }
	if u.Scheme != "http" && u.Scheme != "https" { return fmt.Errorf("unsupported scheme %q", u.Scheme) }
	host := u.Hostname()
	if host == "" { return fmt.Errorf("missing host") }
	if allowLoopback && !caps.loopback { return fmt.Errorf("loopback capability not granted") }
	if !caps.public && !caps.loopback { return fmt.Errorf("no network capability") }
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil { return err }
	for _, ip := range ips {
		if ip.IP.IsLoopback() {
			if !allowLoopback || !caps.loopback { return fmt.Errorf("loopback target denied") }
			continue
		}
		if !caps.public { return fmt.Errorf("public network capability not granted") }
		if ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsUnspecified() || ip.IP.IsMulticast() {
			return fmt.Errorf("protected address denied")
		}
	}
	return nil
}
```

- [ ] **Step 3: Implement host imports**

`httphost.go`:
```go
package wasm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/tetratelabs/wazero/api"
)

type wireHTTPRequest struct {
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	BodyBase64    string            `json:"body_base64,omitempty"`
	TimeoutMS     int               `json:"timeout_ms,omitempty"`
	AllowLoopback bool              `json:"allow_loopback"`
}
type wireHTTPResponse struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers,omitempty"`
	BodyBase64 string            `json:"body_base64,omitempty"`
	Error      *string           `json:"error"`
}

func (h *Host) instantiateHostModule(ctx context.Context) error {
	b := h.runtime.NewHostModuleBuilder("octopus")
	b.NewFunctionBuilder().WithFunc(h.httpRequest).Export("http_request")
	b.NewFunctionBuilder().WithFunc(h.httpResponseLen).Export("http_response_len")
	b.NewFunctionBuilder().WithFunc(h.httpResponseRead).Export("http_response_read")
	b.NewFunctionBuilder().WithFunc(h.httpResponseClose).Export("http_response_close")
	b.NewFunctionBuilder().WithFunc(h.logMessage).Export("log")
	b.NewFunctionBuilder().WithFunc(h.nowMS).Export("now_ms")
	_, err := b.Instantiate(ctx)
	return err
}

func (h *Host) httpRequest(ctx context.Context, m api.Module, reqPtr, reqLen uint32) int32 {
	raw, ok := m.Memory().Read(reqPtr, reqLen)
	if !ok { return errBadArgs }
	var req wireHTTPRequest
	if err := json.Unmarshal(raw, &req); err != nil { return errBadArgs }
	caps := networkCaps{}
	if v, ok := h.caps.Load(m.Name()); ok { caps = v.(networkCaps) }
	if err := checkURL(ctx, req.URL, req.AllowLoopback, caps); err != nil {
		h.opts.Log.Warn("bot http denied", "module", m.Name(), "url", req.URL, "error", err)
		return errSSRF
	}
	resp, code := h.doHTTP(ctx, req, caps)
	if code != 0 { return code }
	h.mu.Lock()
	h.nextHandle++
	handle := h.nextHandle
	h.mu.Unlock()
	h.responses.Store(handle, resp)
	return handle
}

func (h *Host) doHTTP(ctx context.Context, req wireHTTPRequest, caps networkCaps) ([]byte, int32) {
	body, err := base64.StdEncoding.DecodeString(req.BodyBase64)
	if err != nil { return nil, errBadArgs }
	if int64(len(body)) > h.opts.MaxResponseBytes { return nil, errTooLarge }
	timeout := h.opts.HTTPTimeout
	if req.TimeoutMS > 0 { timeout = time.Duration(req.TimeoutMS) * time.Millisecond }
	if timeout > h.opts.HTTPTimeout { timeout = h.opts.HTTPTimeout }
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hreq, err := http.NewRequestWithContext(cctx, req.Method, req.URL, strings.NewReader(string(body)))
	if err != nil { return nil, errBadArgs }
	for k, v := range req.Headers { hreq.Header.Set(k, v) }
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 3 { return fmt.Errorf("too many redirects") }
			return checkURL(ctx, r.URL.String(), req.AllowLoopback, caps)
		},
	}
	resp, err := client.Do(hreq)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded || isTimeout(err) { return nil, errTimeout }
		return nil, errNetwork
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, h.opts.MaxResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil { return nil, errNetwork }
	if int64(len(data)) > h.opts.MaxResponseBytes { return nil, errTooLarge }
	headers := map[string]string{}
	for k := range resp.Header { headers[k] = resp.Header.Get(k) }
	out, _ := json.Marshal(wireHTTPResponse{Status: resp.StatusCode, Headers: headers, BodyBase64: base64.StdEncoding.EncodeToString(data)})
	return out, 0
}

func (h *Host) httpResponseLen(handle int32) uint32 {
	v, ok := h.responses.Load(handle); if !ok { return 0 }
	return uint32(len(v.([]byte)))
}
func (h *Host) httpResponseRead(ctx context.Context, m api.Module, handle int32, ptr, cap uint32) uint32 {
	v, ok := h.responses.Load(handle); if !ok { return 0 }
	buf := v.([]byte)
	if uint32(len(buf)) > cap { return 0 }
	if !m.Memory().Write(ptr, buf) { return 0 }
	return uint32(len(buf))
}
func (h *Host) httpResponseClose(handle int32) { h.responses.Delete(handle) }
func (h *Host) logMessage(_ context.Context, m api.Module, level, ptr, length uint32) {
	buf, ok := m.Memory().Read(ptr, length); if !ok { return }
	msg := string(buf)
	switch level {
	case 0: h.opts.Log.Debug(msg)
	case 1: h.opts.Log.Info(msg)
	case 2: h.opts.Log.Warn(msg)
	default: h.opts.Log.Error(msg)
	}
}
func (h *Host) nowMS() int64 { return time.Now().UTC().UnixMilli() }

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
```
- `CheckRedirect` 复用 `checkURL(..., req.AllowLoopback, caps)`：重定向目标同样过能力/网段校验，最多 3 跳。
- `httpResponseLen` signature lacks `api.Module`; host function can be called with handle only. SDK import signature `(handle int32) -> uint32`; good.
- `httpResponseRead` host function has `ctx, m, handle, ptr, cap`; guest signature `(handle, ptr, cap) -> uint32`; wazero injects ctx/module, matches.
- `logMessage` has ctx/module injected; guest `(level,ptr,len)`.
- `httpRequest` has ctx/module injected; guest `(reqPtr,reqLen)`.
- `nowMS` no params.

- [ ] **Step 4: Test guard and host module instantiation**

`host_test` `TestNewRejectsEmptyDir`; guard tests. Host module instantiation tested in Task 4.
Run: `go test ./pkg/botplugin/wasm -v`.

- [ ] **Step 5: Commit**

```bash
git add pkg/botplugin/wasm
git commit -m "feat(botplugin): host HTTP imports, handles and SSRF guard"
```

---

### Task 3: Plugin SDK (exports + native HTTP)

**Files:** `sdk/go/botplugin/{serve.go,abi_wasm.go,abi_native.go,http_wasm.go,http_native.go}`.

**Interfaces:** `botplugin.Bot`；`Serve(bot)`；`HTTPDo(ctx, HTTPRequest) (HTTPResponse, error)`；`Log/Now`；native `HandleSend/HandleValidate` 供测试。

- [ ] **Step 1: Write SDK native test**

`sdk/go/botplugin/serve_test.go`:
```go
package botplugin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type echoBot struct{}
func (echoBot) Manifest() Manifest { return Manifest{APIVersion: APIV1, ABIVersion: 1, Name: "echo", Capabilities: Capabilities{Send: true}} }
func (echoBot) Validate(map[string]any) error { return nil }
func (echoBot) Send(context.Context, SendRequest) (SendResponse, error) { return SendResponse{StatusCode: 200}, nil }

func TestServeNative(t *testing.T) {
	Serve(echoBot{})
	resp := HandleSend(SendRequest{})
	require.Equal(t, 200, resp.StatusCode)
}
```
- Run → FAIL undefined.

- [ ] **Step 2: Implement common SDK**

`serve.go`:
```go
package botplugin

import (
	"context"
	"encoding/json"

	core "github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type Bot interface {
	Manifest() core.Manifest
	Validate(config map[string]any) error
	Send(ctx context.Context, req core.SendRequest) (core.SendResponse, error)
}
type Manifest = core.Manifest
type ConfigField = core.ConfigField
type Capabilities = core.Capabilities
type SendRequest = core.SendRequest
type SendResponse = core.SendResponse
type Message = core.Message
type PluginError = core.PluginError
const APIV1 = core.APIV1

var active Bot
func Serve(b Bot) { active = b }

func HandleValidate(config map[string]any) (resp map[string]any) {
	defer func() { if r := recover(); r != nil { resp = map[string]any{"error": map[string]string{"code": "panic", "message": "bot panic"}} } }()
	if active == nil { return map[string]any{"error": map[string]string{"code": "no_bot", "message": "Serve not called"}} }
	if err := active.Validate(config); err != nil {
		return map[string]any{"error": map[string]string{"code": "invalid_config", "message": err.Error()}}
	}
	return map[string]any{"ok": true}
}

func HandleSend(req core.SendRequest) (out core.SendResponse) {
	defer func() {
		if r := recover(); r != nil {
			out = core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "panic", Message: "bot panic"}}
		}
	}()
	if active == nil { return core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "no_bot", Message: "Serve not called"}} }
	resp, err := active.Send(context.Background(), req)
	if err != nil { return core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "upstream_error", Message: err.Error()}} }
	return resp
}

func DecodeConfig(cfg map[string]any, out any) error {
	raw, err := json.Marshal(cfg); if err != nil { return err }
	return json.Unmarshal(raw, out)
}
```

- [ ] **Step 3: Implement wasm exports**

`abi_wasm.go`:
```go
//go:build wasip1

package botplugin

import (
	"encoding/json"
	"sync"
	"unsafe"

	core "github.com/yi-nology/octopus-v2/pkg/botplugin"
)

var allocs sync.Map // uint32 -> []byte

func alloc(size uint32) uint32 {
	if size == 0 { return 0 }
	buf := make([]byte, size)
	ptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	allocs.Store(ptr, buf)
	return ptr
}
func bytesAt(ptr, size uint32) []byte {
	if size == 0 { return nil }
	return unsafe.Slice((*byte)(unsafe.Pointer(uintptr(ptr))), size)
}
func retJSON(v any) uint64 {
	b, _ := json.Marshal(v)
	ptr := alloc(uint32(len(b)))
	copy(bytesAt(ptr, uint32(len(b))), b)
	return uint64(ptr)<<32 | uint64(len(b))
}

//go:wasmexport bot_manifest
func botManifest() uint64 {
	if active == nil { return retJSON(core.Manifest{}) }
	return retJSON(active.Manifest())
}

//go:wasmexport bot_validate
func botValidate(ptr, size uint32) uint64 {
	var cfg map[string]any
	if err := json.Unmarshal(bytesAt(ptr, size), &cfg); err != nil {
		return retJSON(map[string]any{"error": map[string]string{"code": "invalid_json", "message": err.Error()}})
	}
	return retJSON(HandleValidate(cfg))
}

//go:wasmexport bot_send
func botSend(ptr, size uint32) uint64 {
	var req core.SendRequest
	if err := json.Unmarshal(bytesAt(ptr, size), &req); err != nil {
		return retJSON(core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "invalid_json", Message: err.Error()}})
	}
	return retJSON(HandleSend(req))
}

//go:wasmexport bot_alloc
func botAlloc(size uint32) uint32 { return alloc(size) }

//go:wasmexport bot_free
func botFree(ptr, size uint32) { allocs.Delete(ptr) }
```

- [ ] **Step 4: Implement native ABI stub**

`abi_native.go`:
```go
//go:build !wasip1

package botplugin

// exported functions only exist in the wasip1 build; Serve/Handle* are common.
```
- No code; package compiles. `Serve` in serve.go.

- [ ] **Step 5: Implement HTTP (native + wasm)**

`http_wasm.go`:
```go
//go:build wasip1

package botplugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
	"unsafe"
)

//go:wasmimport octopus http_request
func hostHTTPRequest(reqPtr, reqLen uint32) int32
//go:wasmimport octopus http_response_len
func hostHTTPResponseLen(handle int32) uint32
//go:wasmimport octopus http_response_read
func hostHTTPResponseRead(handle int32, ptr, cap uint32) uint32
//go:wasmimport octopus http_response_close
func hostHTTPResponseClose(handle int32)
//go:wasmimport octopus log
func hostLog(level, ptr, length uint32)
//go:wasmimport octopus now_ms
func hostNowMS() int64

type HTTPRequest struct {
	Method        string
	URL           string
	Headers       map[string]string
	Body          []byte
	TimeoutMS     int
	AllowLoopback bool
}
type HTTPResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

type wireReq struct {
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	BodyBase64    string            `json:"body_base64,omitempty"`
	TimeoutMS     int               `json:"timeout_ms,omitempty"`
	AllowLoopback bool              `json:"allow_loopback"`
}
type wireResp struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers,omitempty"`
	BodyBase64 string            `json:"body_base64,omitempty"`
	Error      *string           `json:"error"`
}

func HTTPDo(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	if req.TimeoutMS == 0 { req.TimeoutMS = int((30 * time.Second) / time.Millisecond) }
	wire := wireReq{Method: req.Method, URL: req.URL, Headers: req.Headers,
		BodyBase64: base64.StdEncoding.EncodeToString(req.Body), TimeoutMS: req.TimeoutMS, AllowLoopback: req.AllowLoopback}
	raw, _ := json.Marshal(wire)
	ptr := alloc(uint32(len(raw)))
	copy(bytesAt(ptr, uint32(len(raw))), raw)
	handle := hostHTTPRequest(ptr, uint32(len(raw)))
	allocs.Delete(ptr)
	if handle < 0 { return HTTPResponse{}, fmt.Errorf("host http error %d", handle) }
	defer hostHTTPResponseClose(handle)
	n := hostHTTPResponseLen(handle)
	if n == 0 { return HTTPResponse{}, fmt.Errorf("empty host response") }
	buf := make([]byte, n)
	bptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	if got := hostHTTPResponseRead(handle, bptr, n); got != n { return HTTPResponse{}, fmt.Errorf("short host read") }
	var wr wireResp
	if err := json.Unmarshal(buf, &wr); err != nil { return HTTPResponse{}, err }
	body, _ := base64.StdEncoding.DecodeString(wr.BodyBase64)
	if wr.Error != nil { return HTTPResponse{}, fmt.Errorf("%s", *wr.Error) }
	return HTTPResponse{Status: wr.Status, Headers: wr.Headers, Body: body}, nil
}
func Log(level int, msg string) {
	ptr := alloc(uint32(len(msg)))
	copy(bytesAt(ptr, uint32(len(msg))), msg)
	hostLog(uint32(level), ptr, uint32(len(msg)))
	allocs.Delete(ptr)
}
func Now() time.Time { return time.UnixMilli(hostNowMS()).UTC() }
```
- Need `unsafe` import in http_wasm.go. It uses `unsafe.Pointer`; add.
- `HTTPDo` ignores ctx; host timeout; fine. Could check ctx.Done before.
- The host `http_request` response JSON has `error` field; if host returns non-2xx, `Error` nil, body/status; bot decides.
- `HTTPResponse` type duplicated in wasm/native files; fine with build tags.

`http_native.go`:
```go
//go:build !wasip1

package botplugin

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

type HTTPRequest struct { Method, URL string; Headers map[string]string; Body []byte; TimeoutMS int; AllowLoopback bool }
type HTTPResponse struct { Status int; Headers map[string]string; Body []byte }

func HTTPDo(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	timeout := 30 * time.Second
	if req.TimeoutMS > 0 { timeout = time.Duration(req.TimeoutMS) * time.Millisecond }
	cctx, cancel := context.WithTimeout(ctx, timeout); defer cancel()
	hreq, err := http.NewRequestWithContext(cctx, req.Method, req.URL, strings.NewReader(string(req.Body)))
	if err != nil { return HTTPResponse{}, err }
	for k, v := range req.Headers { hreq.Header.Set(k, v) }
	resp, err := http.DefaultClient.Do(hreq)
	if err != nil { return HTTPResponse{}, err }
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil { return HTTPResponse{}, err }
	headers := map[string]string{}
	for k := range resp.Header { headers[k] = resp.Header.Get(k) }
	return HTTPResponse{Status: resp.StatusCode, Headers: headers, Body: body}, nil
}
func Log(level int, msg string) {}
func Now() time.Time { return time.Now().UTC() }
```
Add `io`.

- [ ] **Step 6: Run native SDK test and WASM build**

```bash
go test ./sdk/go/botplugin -v
GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -buildmode=c-shared -o /tmp/sdk.wasm ./sdk/go/botplugin
```
Expected: native test passes; WASM build fails with "requires exactly one main package" because SDK isn't main. That's expected; build a fixture instead in Task 4. To verify exports, use a tiny `tests/fixtures/echobot` after Task 4.

- [ ] **Step 7: Commit**

```bash
git add sdk/go/botplugin
git commit -m "feat(botplugin-sdk): ABI exports, native http and log/now"
```

---

### Task 4: Test fixture + host integration tests

**Files:** `tests/fixtures/echobot/main.go`, `internal/testkit/wasm.go`, `pkg/botplugin/wasm/host_test.go`（expand）.

**Interfaces:** `testkit.BuildWASM(t, pkg, out)`；host tests.

- [ ] **Step 1: Write echobot fixture**

`tests/fixtures/echobot/main.go`:
```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type echo struct{}

func (echo) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "echobot", DisplayName: "Echo",
		Version: "1.0.0", Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "url", Type: "string", Required: true},
			{Key: "sleep_ms", Type: "number"},
		},
		SecretFields: nil,
	}
}
func (echo) Validate(cfg map[string]any) error {
	if s, _ := cfg["url"].(string); s == "" { return fmt.Errorf("url is required") }
	return nil
}
func (echo) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	url, _ := req.Config["url"].(string)
	if sleep, ok := req.Config["sleep_ms"].(float64); ok && sleep > 0 {
		time.Sleep(time.Duration(sleep) * time.Millisecond)
	}
	body, _ := json.Marshal(map[string]any{"content": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: url, Body: body,
		Headers: map[string]string{"Content-Type": "application/json"},
		AllowLoopback: true,
	})
	if err != nil { return bot.SendResponse{}, err }
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(echo{}) }
func main() {}
```
Add `time` import.
- Native `go test ./...` includes this main package; compiles with native SDK. It has no tests. `go vet` fine.
- For WASM build, `time.Sleep` compiles.

- [ ] **Step 2: Implement build helper**

`internal/testkit/wasm.go`:
```go
package testkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func BuildWASM(t *testing.T, pkg, out string) {
	t.Helper()
	root := repoRoot(t)
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, pkg)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil { t.Fatalf("build wasm: %v\n%s", err, b) }
}
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}
```
- `internal/testkit` can be imported by `pkg/botplugin/wasm` tests? `pkg` importing `internal` is allowed within the same module (internal visibility is based on parent `github.com/yi-nology/octopus-v2`; `pkg/...` is under it). Yes, any package in the module can import `internal/testkit`. But `pkg` is intended library; test-only import of internal/testkit is okay? Test package `wasm` (not `wasm_test`) imports internal/testkit; allowed. To keep `pkg` clean, use `pkg/botplugin/wasm/wasmtest` helper (not `internal`). But building requires repo root; can compute. Use `internal/testkit` is fine for tests; the spec's `pkg` library boundary is about production imports. Keep.

- [ ] **Step 3: Host tests**

`host_test.go`：
```go
func TestHostLoadValidateSend(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "echobot.wasm")
	testkit.BuildWASM(t, "./tests/fixtures/echobot", out)

	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body); got = string(b)
		w.WriteHeader(200); _, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	h, err := New(context.Background(), dir, Options{MaxInstances: 2, CallTimeout: 5 * time.Second})
	require.NoError(t, err); defer h.Close(context.Background())
	require.Equal(t, "echobot", h.Manifests()[0].Name)
	require.NoError(t, h.Validate(context.Background(), "echobot", map[string]any{"url": srv.URL}))
	require.Error(t, h.Validate(context.Background(), "echobot", map[string]any{}))
	res, err := h.Send(context.Background(), "echobot", map[string]any{"url": srv.URL}, botplugin.Message{Content: "hi"})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)
	require.JSONEq(t, `{"content":"hi"}`, got)
}

func TestHostTimeoutReplacesInstance(t *testing.T) {
	// build echobot; Send with sleep_ms=2000 and CallTimeout=100ms
	// require error; then Send again with sleep 0 and a fresh server -> succeeds
}

func TestHostRejectsBadPlugin(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bad.wasm"), []byte("not wasm"), 0o600)
	_, err := New(context.Background(), dir, Options{MaxInstances: 1})
	require.Error(t, err)
}
```
- `TestHostTimeoutReplacesInstance`: guest `time.Sleep` may not be interruptible by wazero CloseOnContextDone? CloseOnContextDone closes module, but a Go WASM function sleeping may not check; wazero can close module and the call returns error. Test in implementation; if not, use a plugin infinite loop; `CloseOnContextDone` interrupts. We can make echobot config `spin` to busy-loop; Go scheduler? Wasm single-thread; wazero closes module and returns sys.ExitError. Fine.
- Timeout test needs a plugin that sleeps; `time.Sleep` in Go wasm uses `nanosleep` WASI; wazero's CloseOnContextDone interrupts host functions. Should work.
- `Host.Send` returns error; instance bad -> refill; second send works.
- Tests compile the plugin each test (~seconds). Use `TestMain`? Acceptable. Could build once per package with `sync.Once`; but t.TempDir per test. Build to a shared temp dir via `TestMain`; plan can mention `buildOnce`. Keep simple.
- `go test ./pkg/botplugin/wasm -v` (may take 10s).

- [ ] **Step 4: Ensure WASM exports present**

Add a test that parses export section or calls manifest; `New` succeeds implies exports. Good.

- [ ] **Step 5: Commit**

```bash
git add tests/fixtures/echobot internal/testkit pkg/botplugin/wasm
git commit -m "test(botplugin): wasm fixture and host load/validate/send/timeout tests"
```

---

### Task 5: Bots — webhook + feishu_bot

**Files:** `bots/webhook/{main.go,main_test.go}`, `bots/feishu_bot/{main.go,main_test.go}`.

**Interfaces:** each `package main` implements SDK `Bot`; `init` calls `Serve`; `main` empty.

- [ ] **Step 1: webhook bot**

`bots/webhook/main.go`:
```go
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type webhook struct{}
func (webhook) Manifest() bot.Manifest {
	return bot.Manifest{APIVersion: bot.APIV1, ABIVersion: 1, Name: "webhook", DisplayName: "Webhook", Version: "1.0.0",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "url", Type: "string", Required: true},
			{Key: "headers", Type: "json"},
			{Key: "secret", Type: "password"},
		}, SecretFields: []string{"secret"}}
}
func (webhook) Validate(cfg map[string]any) error {
	if s, _ := cfg["url"].(string); s == "" { return fmt.Errorf("url is required") }
	return nil
}
func (webhook) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	url, _ := req.Config["url"].(string)
	headers := map[string]string{"Content-Type": "application/json"}
	if raw, ok := req.Config["headers"]; ok {
		switch v := raw.(type) {
		case map[string]any:
			for k, hv := range v { headers[k] = fmt.Sprint(hv) }
		case string:
			_ = json.Unmarshal([]byte(v), &headers)
		}
	}
	body, _ := json.Marshal(map[string]any{"content": req.Message.Content, "format": req.Message.Format})
	if secret, _ := req.Config["secret"].(string); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret)); mac.Write(body)
		headers["X-Octopus-Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{Method: http.MethodPost, URL: url, Headers: headers, Body: body})
	if err != nil { return bot.SendResponse{}, err }
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}
func init() { bot.Serve(webhook{}) }
func main() {}
```

`main_test.go`:
```go
func TestWebhookSendAndSignature(t *testing.T) {
	var got map[string]any; var sig string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got); sig = r.Header.Get("X-Octopus-Signature"); w.WriteHeader(204)
	}))
	defer srv.Close()
	resp, err := webhook{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"url": srv.URL, "secret": "s"},
		Message: bot.Message{Content: "hi", Format: "text"},
	})
	require.NoError(t, err); require.Equal(t, 204, resp.StatusCode)
	require.Equal(t, "hi", got["content"]); require.NotEmpty(t, sig)
}
```

- [ ] **Step 2: feishu_bot**

Manifest config `webhook_url` required, `sign_secret` password; Send:
```go
body := map[string]any{"msg_type": "text", "content": map[string]any{"text": req.Message.Content}}
if secret != "" {
	ts := strconv.FormatInt(bot.Now().Unix(), 10)
	sign := feishuSign(ts, secret)
	body["timestamp"] = ts; body["sign"] = sign
}
```
- `feishuSign` HMAC-SHA256 key=`timestamp+"\n"+secret`, empty message, base64.
- Test: httptest, assert body fields and sign.
- Native test uses `bot.Now()`.

- [ ] **Step 3: Build WASM for both**

```bash
for b in webhook feishu_bot; do GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -buildmode=c-shared -o /tmp/$b.wasm ./bots/$b; done
```
- Verify `ls -lh` ~1.8MB.

- [ ] **Step 4: Commit**

```bash
git add bots/webhook bots/feishu_bot
git commit -m "feat(bots): webhook and feishu_bot WASM plugins"
```

---

### Task 6: Bots — telegram + onebot

**Files:** `bots/telegram/{main.go,main_test.go}`, `bots/onebot/{main.go,main_test.go}`.

- [ ] **Step 1: telegram bot**

- Config: `bot_token` (password, required), `chat_id` (string, required). SecretFields `bot_token`.
- `Send`: URL `https://api.telegram.org/bot<token>/sendMessage`; body `{"chat_id":..., "text":...}`; response non-2xx -> `SendResponse{StatusCode, Body}` (delivery classifies).
- Test with `var telegramAPIBase = "https://api.telegram.org"`; test overrides to httptest; assert path `/botTOKEN/sendMessage` and JSON.

- [ ] **Step 2: onebot bot**

- Config: `api_base` required, `access_token` password, `target_type` select group/private default group, `target_id` required. SecretFields `access_token`; capabilities public+loopback.
- `Send`: path `/send_group_msg` or `/send_private_msg`; body `{group_id|user_id: target, message: content}`; parse `target_id` as int64 if possible (OneBot expects number), else string; `Authorization: Bearer token` if set; `AllowLoopback: true`.
- Test with httptest; assert path/body/auth.
- Note: OneBot v11 API base may include `/`; trim trailing slash.

- [ ] **Step 3: Native tests + WASM builds**

```bash
go test ./bots/telegram ./bots/onebot -v
for b in telegram onebot; do GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -buildmode=c-shared -o /tmp/$b.wasm ./bots/$b; done
```

- [ ] **Step 4: Commit**

```bash
git add bots/telegram bots/onebot
git commit -m "feat(bots): telegram and onebot WASM plugins"
```

---

### Task 7: Build script + catalog/notifier adapters + wiring

**Files:** `script/build_bots.sh`, `internal/modules/channel/adapter/wasm/catalog.go`, `internal/modules/delivery/adapter/wasm/notifier.go`, `cmd/octopusd/main.go`（替换 static/noop）.

**Interfaces:** `channelwasm.NewCatalog(host *wasm.Host) *Catalog`；`deliverywasm.NewNotifier(host *wasm.Host) *Notifier`.

- [ ] **Step 1: Build script**

`script/build_bots.sh`:
```bash
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p plugins/bots
for bot in webhook feishu_bot telegram onebot; do
  GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 \
    go build -buildmode=c-shared -trimpath -ldflags="-s -w" \
    -o "plugins/bots/${bot}.wasm" "./bots/${bot}"
done
ls -lh plugins/bots/*.wasm
```
- `chmod +x`.
- Makefile `bots` target and `run: bots build`; `.gitignore` `plugins/bots/*.wasm`; `plugins/bots/.gitkeep`.

- [ ] **Step 2: Catalog adapter**

`catalog.go`:
```go
package wasm

import (
	"context"

	"github.com/yi-nology/octopus-v2/internal/modules/channel/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

type Catalog struct{ host *botwasm.Host }
func NewCatalog(h *botwasm.Host) *Catalog { return &Catalog{host: h} }
func (c *Catalog) List() []botplugin.Manifest { return c.host.Manifests() }
func (c *Catalog) Get(name string) (botplugin.Manifest, bool) { return c.host.Manifest(name) }
func (c *Catalog) Validate(ctx context.Context, name string, cfg map[string]any) error {
	return c.host.Validate(ctx, name, cfg)
}
var _ port.BotCatalog = (*Catalog)(nil)
```
- Package name conflict `wasm`; fine.

- [ ] **Step 3: Notifier adapter**

`notifier.go`:
```go
package wasm

import (
	"context"

	"github.com/yi-nology/octopus-v2/internal/modules/delivery/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

type Notifier struct{ host *botwasm.Host }
func NewNotifier(h *botwasm.Host) *Notifier { return &Notifier{host: h} }
func (n *Notifier) Send(ctx context.Context, bot string, config map[string]any, msg port.Message) (port.Result, error) {
	res, err := n.host.Send(ctx, bot, config, botplugin.Message{Content: msg.Content, Format: msg.Format, Metadata: msg.Metadata})
	out := port.Result{StatusCode: res.StatusCode, Body: res.Body, RetryAfter: res.RetryAfter}
	return out, err
}
var _ port.Notifier = (*Notifier)(nil)
```

- [ ] **Step 4: Wire main**

`cmd/octopusd/main.go`:
```go
botHost, err := botwasm.New(ctx, cfg.Bots.Dir, botwasm.Options{
	MaxInstances: cfg.Bots.MaxInstances,
	MemoryPages:  cfg.Bots.MemoryPages,
	CallTimeout:  cfg.Bots.CallTimeout,
})
if err != nil { log.Fatalf("load bots: %v", err) }
defer botHost.Close(context.Background())

catalog := channelwasm.NewCatalog(botHost)
notifier := deliverywasm.NewNotifier(botHost)
```
- Remove `catalog.NewStatic()` and `notifier.NewNoop()` imports. Keep Plan 1 static catalog file for handler tests or delete it and use a test fake; production must have exactly one manifest source（WASM host）。
- `/readyz` 追加 bot registry 检查：`len(botHost.Manifests()) > 0`，否则 503；Plan 1 的 DB ping 保留。

- [ ] **Step 5: Verify and commit**

```bash
bash script/build_bots.sh
go test ./internal/modules/channel/... ./internal/modules/delivery/...
go build ./...
```

---

### Task 8: E2E + fail-fast + metrics + CI/Docker/docs

**Files:** `tests/e2e/wasm_send_test.go`, `pkg/botplugin/wasm/metrics.go`, `.github/workflows/ci.yml`, `Dockerfile`, `README.md`, `Makefile`.

- [ ] **Step 0: Bot metrics**

`pkg/botplugin/wasm/metrics.go`:
```go
package wasm

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	oekitmetrics "github.com/oekit/metrics"
)

var (
	botCalls = promauto.With(oekitmetrics.Registry).NewCounterVec(prometheus.CounterOpts{
		Name: "octopus_bot_call_total", Help: "WASM bot calls",
	}, []string{"bot", "op", "status"})
	botDuration = promauto.With(oekitmetrics.Registry).NewHistogramVec(prometheus.HistogramOpts{
		Name: "octopus_bot_call_duration_seconds", Help: "WASM bot call latency",
		Buckets: prometheus.DefBuckets,
	}, []string{"bot", "op"})
)
```
- `Host.Validate`/`Send` 用 `defer` 记录 `botCalls.WithLabelValues(name, op, status).Inc()` 与 `botDuration.Observe(time.Since(start).Seconds())`。
- `/metrics` 由 Plan 1 的 `oekit/hertz/metrics` 暴露；`oekitmetrics.Registry` 是同一 Gatherer。

- [ ] **Step 1: OneBot E2E**

`tests/e2e/wasm_send_test.go`:
1. `testkit.BuildWASM(t, "./bots/onebot", dir+"/onebot.wasm")`.
2. `botwasm.New` with dir; `channelwasm.NewCatalog`, `deliverywasm.NewNotifier`.
3. SQLite + Plan 1 migrations; real repos/apps; `deliveryapp.New`.
4. httptest server records `/send_group_msg`; create channel type `onebot` with `api_base=srv.URL`, `target_type=group`, `target_id=123`.
5. Create template; Enqueue; worker tick (or `ProcessJob`).
6. Assert server got message; `GET /sends/{id}` status succeeded.
- This uses Plan 1 composition pieces directly, not full `main`; no HTTP server needed (optional).
- If `channel` app `TestChannel` calls plugin validate; assert it passes.

- [ ] **Step 2: Fail-fast tests**

- `TestMainFailsOnBadPlugin`: host New with garbage `.wasm` -> error (already Task 4).
- `TestDuplicateManifestFails`: copy echobot.wasm twice -> New error. Add to host tests.
- `TestPluginCannotUseLoopbackWithoutCapability`: build a fixture with network `["public"]` that sets AllowLoopback true; host Send -> CallError code `ssrf`; add `tests/fixtures/echopublic`.
- `TestPluginTimeout` already.

- [ ] **Step 3: CI**

Add job:
```yaml
  wasm:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: {go-version-file: go.mod, cache: true}
      - run: bash script/build_bots.sh
      - run: test $(ls plugins/bots/*.wasm | wc -l) -eq 4
      - uses: actions/upload-artifact@v4
        with: {name: bots, path: plugins/bots/*.wasm}
```
- Test job runs `go test -race ./...`; host tests build WASM (requires Go only).
- Docker job builds image.

- [ ] **Step 4: Docker**

Builder:
```dockerfile
FROM golang:1.26.12 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN bash script/build_bots.sh
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/octopusd ./cmd/octopusd

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/octopusd /octopusd
COPY --from=build /src/plugins/bots /plugins/bots
COPY --from=build /src/etc/config-local.yaml /etc/octopus/config.yaml
USER nonroot:nonroot
EXPOSE 8080 9090
ENTRYPOINT ["/octopusd","-config","/etc/octopus/config.yaml"]
```
- Config `bots.dir: /plugins/bots` in container config (env override or separate `etc/config-container.yaml`). Add.
- Docker healthcheck? distroless no shell; skip.

- [ ] **Step 5: Docs + final verify**

README: bot plugin model, `make bots`, manifest/ABI, 4 bots, security.
AGENTS.md (v2) maybe.
```bash
gofmt -w .
go vet ./...
go test -race ./...
staticcheck ./...
govulncheck ./...
bash script/build_bots.sh
docker build -t octopus-v2:dev .
```

- [ ] **Step 6: Commit**

```bash
git add .
git commit -m "feat: wire wasm bots, e2e, fail-fast gates and docker"
```

---

## Self-Review Checklist

- [ ] Guest exports exactly: `_initialize`, `bot_manifest`, `bot_validate`, `bot_send`, `bot_alloc`, `bot_free`.
- [ ] Host imports exactly: `http_request`, `http_response_len`, `http_response_read`, `http_response_close`, `log`, `now_ms`.
- [ ] `(ptr<<32|len)` order correct on both sides.
- [ ] `bot_alloc` buffers stay alive until `bot_free`; host frees request + response buffers.
- [ ] `Serve` called in bot `init`（`_initialize` 阶段），否则 manifest 为空 → 启动 fail-fast。
- [ ] 超时/崩溃实例被销毁并补池；后续调用不永久卡死。
- [ ] `allow_loopback` 只对 manifest 含 `loopback` 的插件生效；私网/链路本地永远拒绝。
- [ ] 响应 8MiB 上限、调用 30s 上限、HTTP 不自动重试。
- [ ] 4 个 `.wasm` 可构建、可加载、manifest 正确；坏插件启动失败。
- [ ] Plan 1 的 `BotCatalog`/`Notifier` 端口未被修改；业务层零改动。

## Execution Handoff

Plan 2 与 Plan 1 独立可执行，但依赖 Plan 1 的端口和组合根。建议顺序：Plan 1 → Plan 2。

Two execution options:

1. **Subagent-Driven (recommended)** — 每个 task 派 fresh subagent，task 间 review。
2. **Inline Execution** — 当前会话按 executing-plans 批量执行，checkpoint review。