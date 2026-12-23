package wasm

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/oekit/concurrency/async"
	"github.com/tetratelabs/wazero/api"
)

// WebSocket host imports：guest 无法开 socket，双向 bot（企微 AIBot）需要
// 由 host 维持连接、guest 通过 handle 读写 JSON 帧。

type wireWSOpen struct {
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	AllowLoopback bool              `json:"allow_loopback,omitempty"`
}

type wsConn struct {
	conn      *websocket.Conn
	owner     string // guest module name（实例销毁时关闭其连接）
	writeMu   sync.Mutex
	readMu    sync.Mutex
	msgs      chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

func newWSConn(conn *websocket.Conn, owner string) *wsConn {
	c := &wsConn{conn: conn, owner: owner, msgs: make(chan []byte, 64), done: make(chan struct{})}
	async.GoSafeWithContextLabeled(context.Background(), "bot-ws-reader", c.readLoop)
	return c
}

func (c *wsConn) readLoop(ctx context.Context) {
	defer close(c.msgs)
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		select {
		case c.msgs <- data:
		case <-c.done:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (c *wsConn) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

// read 等待下一条消息；timeout/closed 用于区分超时与连接已断。
func (c *wsConn) read(timeout time.Duration) (data []byte, closed, ok bool) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case data, open := <-c.msgs:
		if !open {
			return nil, true, false
		}
		return data, false, true
	case <-t.C:
		return nil, false, false
	case <-c.done:
		return nil, true, false
	}
}

func (h *Host) wsGet(owner string, id int32) *wsConn {
	h.wsMu.Lock()
	defer h.wsMu.Unlock()
	c := h.ws[id]
	// 访问控制按插件隔离（state KV 桥接的 handle 需被发送池实例复用）；
	// c.owner 保留创建实例名用于 closeWSByOwner 精确回收。
	if c == nil || pluginKey(c.owner) != pluginKey(owner) {
		return nil
	}
	return c
}

func (h *Host) wsDrop(owner string, id int32) {
	h.wsMu.Lock()
	c := h.ws[id]
	if c == nil || pluginKey(c.owner) != pluginKey(owner) {
		h.wsMu.Unlock()
		return
	}
	delete(h.ws, id)
	h.wsMu.Unlock()
	c.close()
}

func (h *Host) wsOpen(ctx context.Context, m api.Module, reqPtr, reqLen uint32) int32 {
	raw, ok := m.Memory().Read(reqPtr, reqLen)
	if !ok {
		return errBadArgs
	}
	var req wireWSOpen
	if err := json.Unmarshal(raw, &req); err != nil || req.URL == "" {
		return errBadArgs
	}
	caps := networkCaps{}
	if v, ok := h.caps.Load(m.Name()); ok {
		caps = v.(networkCaps)
	}
	if err := checkWSURL(ctx, req.URL, req.AllowLoopback, caps); err != nil {
		h.opts.Log.Warn("bot ws denied", "module", m.Name(), "url", req.URL, "error", err)
		return errSSRF
	}
	headers := http.Header{}
	for k, v := range req.Headers {
		headers.Set(k, v)
	}
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		Proxy:            nil,
		NetDialContext:   wsNetDial(req.AllowLoopback, caps),
	}
	conn, resp, err := dialer.DialContext(ctx, req.URL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		h.opts.Log.Warn("bot ws dial failed", "module", m.Name(), "url", req.URL, "error", err)
		return errNetwork
	}
	conn.SetReadLimit(1 << 20)
	c := newWSConn(conn, m.Name())
	h.wsMu.Lock()
	h.wsNext++
	id := h.wsNext
	h.ws[id] = c
	h.wsMu.Unlock()
	return id
}

// closeWSByOwner 关闭某 guest 实例打开的全部连接（实例销毁/停机路径）。
func (h *Host) closeWSByOwner(owner string) {
	if owner == "" {
		return
	}
	h.wsMu.Lock()
	for id, c := range h.ws {
		if c.owner == owner {
			c.close()
			delete(h.ws, id)
		}
	}
	h.wsMu.Unlock()
}

func (h *Host) wsRead(_ context.Context, m api.Module, handle int32, timeoutMS, outPtr, outCap uint32) int32 {
	c := h.wsGet(m.Name(), handle)
	if c == nil {
		return errBadArgs
	}
	timeout := time.Duration(timeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 40 * time.Second
	}
	c.readMu.Lock()
	defer c.readMu.Unlock()
	data, closed, ok := c.read(timeout)
	if !ok {
		if closed {
			h.wsDrop(m.Name(), handle)
			return errNetwork
		}
		return 0
	}
	if uint32(len(data)) > outCap {
		return errTooLarge
	}
	if len(data) > 0 && !m.Memory().Write(outPtr, data) {
		return errBadArgs
	}
	return int32(len(data))
}

func (h *Host) wsWrite(_ context.Context, m api.Module, handle int32, ptr, size uint32) int32 {
	c := h.wsGet(m.Name(), handle)
	if c == nil {
		return errBadArgs
	}
	data, ok := m.Memory().Read(ptr, size)
	if !ok {
		return errBadArgs
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		h.wsDrop(m.Name(), handle)
		return errNetwork
	}
	return 0
}

func (h *Host) wsClose(_ context.Context, m api.Module, handle int32) {
	h.wsDrop(m.Name(), handle)
}

// wsNetDial 在连接层复检解析结果并直连已校验 IP（checkWSURL 只覆盖字面量/首次解析，
// 这里防 DNS rebinding 到内网）。
func wsNetDial(allowLoopback bool, caps networkCaps) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			if err := checkWSIP(ip.IP, allowLoopback, caps); err != nil {
				lastErr = err
				continue
			}
			d := net.Dialer{Timeout: 10 * time.Second}
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("no usable address for %s", host)
		}
		return nil, lastErr
	}
}
