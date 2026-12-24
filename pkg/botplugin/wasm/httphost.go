package wasm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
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
	// SMTP imports 与 HTTP 同模块（向后兼容：旧插件只 import 自己认识的名字）
	b.NewFunctionBuilder().WithFunc(h.smtpRequest).Export("smtp_request")
	b.NewFunctionBuilder().WithFunc(h.smtpResponseLen).Export("smtp_response_len")
	b.NewFunctionBuilder().WithFunc(h.smtpResponseRead).Export("smtp_response_read")
	b.NewFunctionBuilder().WithFunc(h.smtpResponseClose).Export("smtp_response_close")
	// 进程内状态 KV（receive → send 的短生命周期凭证桥接，如微信 context_token）
	b.NewFunctionBuilder().WithFunc(h.stateSet).Export("state_set")
	b.NewFunctionBuilder().WithFunc(h.stateGet).Export("state_get")
	// WebSocket 长连接（双向 bot，如企微 AIBot）
	b.NewFunctionBuilder().WithFunc(h.wsOpen).Export("ws_open")
	b.NewFunctionBuilder().WithFunc(h.wsRead).Export("ws_read")
	b.NewFunctionBuilder().WithFunc(h.wsWrite).Export("ws_write")
	b.NewFunctionBuilder().WithFunc(h.wsClose).Export("ws_close")
	_, err := b.Instantiate(ctx)
	return err
}

func (h *Host) httpRequest(ctx context.Context, m api.Module, reqPtr, reqLen uint32) int32 {
	raw, ok := m.Memory().Read(reqPtr, reqLen)
	if !ok {
		return errBadArgs
	}
	var req wireHTTPRequest
	if err := json.Unmarshal(raw, &req); err != nil || req.Method == "" {
		return errBadArgs
	}
	caps := networkCaps{}
	if v, ok := h.caps.Load(m.Name()); ok {
		caps = v.(networkCaps)
	}
	if err := checkURL(ctx, req.URL, req.AllowLoopback, caps); err != nil {
		h.opts.Log.Warn("bot http denied", "module", m.Name(), "url", req.URL, "error", err)
		return errSSRF
	}
	resp, code := h.doHTTP(ctx, req, caps)
	if code != 0 {
		return code
	}
	return h.storeResponse(m.Name(), resp)
}

func (h *Host) doHTTP(ctx context.Context, req wireHTTPRequest, caps networkCaps) ([]byte, int32) {
	body, err := base64.StdEncoding.DecodeString(req.BodyBase64)
	if err != nil {
		return nil, errBadArgs
	}
	if int64(len(body)) > h.opts.MaxResponseBytes {
		return nil, errTooLarge
	}
	timeout := h.opts.HTTPTimeout
	if req.TimeoutMS > 0 {
		d := time.Duration(req.TimeoutMS) * time.Millisecond
		if d < timeout {
			timeout = d
		}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	hreq, err := http.NewRequestWithContext(cctx, req.Method, req.URL, bytes.NewReader(body))
	if err != nil {
		return nil, errBadArgs
	}
	for k, v := range req.Headers {
		hreq.Header.Set(k, v)
	}
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true, // 单次 guest 调用生命周期短，禁复用避免 idle 连接泄漏
			// 连接层复检解析结果并直连已校验 IP：checkURL 只看首次解析，
			// 缺这层会被 DNS rebinding（首查公网、拨号时解析到内网）绕过。
			DialContext: wsNetDial(req.AllowLoopback, caps),
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			return checkURL(ctx, r.URL.String(), req.AllowLoopback, caps)
		},
	}
	defer client.CloseIdleConnections()
	resp, err := client.Do(hreq)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded || isTimeout(err) {
			return nil, errTimeout
		}
		return nil, errNetwork
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, h.opts.MaxResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, errNetwork
	}
	if int64(len(data)) > h.opts.MaxResponseBytes {
		return nil, errTooLarge
	}
	headers := map[string]string{}
	for k := range resp.Header {
		headers[k] = resp.Header.Get(k)
	}
	out, _ := json.Marshal(wireHTTPResponse{
		Status: resp.StatusCode, Headers: headers,
		BodyBase64: base64.StdEncoding.EncodeToString(data),
	})
	return out, 0
}

func (h *Host) httpResponseLen(_ context.Context, m api.Module, handle int32) uint32 {
	buf, ok := h.loadResponseFor(m.Name(), handle)
	if !ok {
		return 0
	}
	return uint32(len(buf))
}

func (h *Host) httpResponseRead(_ context.Context, m api.Module, handle int32, ptr, capacity uint32) uint32 {
	buf, ok := h.loadResponseFor(m.Name(), handle)
	if !ok {
		return 0
	}
	if uint32(len(buf)) > capacity {
		return 0
	}
	if !m.Memory().Write(ptr, buf) {
		return 0
	}
	return uint32(len(buf))
}

func (h *Host) httpResponseClose(_ context.Context, m api.Module, handle int32) {
	h.deleteResponseFor(m.Name(), handle)
}

func (h *Host) logMessage(_ context.Context, m api.Module, level, ptr, length uint32) {
	buf, ok := m.Memory().Read(ptr, length)
	if !ok {
		return
	}
	msg := string(buf)
	switch level {
	case 0:
		h.opts.Log.Debug(msg)
	case 1:
		h.opts.Log.Info(msg)
	case 2:
		h.opts.Log.Warn(msg)
	default:
		h.opts.Log.Error(msg)
	}
}

func (h *Host) nowMS() int64 { return time.Now().UTC().UnixMilli() }

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
