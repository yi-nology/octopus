package wasm

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"

	"github.com/tetratelabs/wazero/api"
	"time"
)

// smtpHostErr host 侧 SMTP 失败的负错误码（与 HTTP imports 编号错开）。
const smtpErrBadArgs int32 = -11

type wireSMTPRequest struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	Subject  string   `json:"subject"`
	Body     string   `json:"body"`
	HTML     bool     `json:"html,omitempty"`
	UseTLS   bool     `json:"use_tls,omitempty"`
}

type wireSMTPResponse struct {
	Status int     `json:"status"`
	Body   string  `json:"body,omitempty"`
	Error  *string `json:"error"`
}

func (h *Host) smtpResponseLen(handle int32) uint32 {
	v, ok := h.responses.Load(handle)
	if !ok {
		return 0
	}
	return uint32(len(v.([]byte)))
}

func (h *Host) smtpResponseRead(_ context.Context, m api.Module, handle int32, ptr, capacity uint32) uint32 {
	v, ok := h.responses.Load(handle)
	if !ok {
		return 0
	}
	buf := v.([]byte)
	if uint32(len(buf)) > capacity {
		return 0
	}
	if !m.Memory().Write(ptr, buf) {
		return 0
	}
	return uint32(len(buf))
}

func (h *Host) smtpResponseClose(handle int32) { h.responses.Delete(handle) }

// registerSMTPImports 挂载 smtp_request/smtp_response_* 四个 host imports
// （向后兼容：旧插件只解析自己认识的 import 名）。
func (h *Host) registerSMTPImports(ctx context.Context) error {
	b := h.runtime.NewHostModuleBuilder("octopus")
	b.NewFunctionBuilder().WithFunc(h.smtpRequest).Export("smtp_request")
	b.NewFunctionBuilder().WithFunc(h.smtpResponseLen).Export("smtp_response_len")
	b.NewFunctionBuilder().WithFunc(h.smtpResponseRead).Export("smtp_response_read")
	b.NewFunctionBuilder().WithFunc(h.smtpResponseClose).Export("smtp_response_close")
	_, err := b.Instantiate(ctx)
	return err
}

func (h *Host) smtpRequest(ctx context.Context, m api.Module, reqPtr, reqLen uint32) int32 {
	raw, ok := m.Memory().Read(reqPtr, reqLen)
	if !ok {
		return smtpErrBadArgs
	}
	var req wireSMTPRequest
	if err := json.Unmarshal(raw, &req); err != nil || req.Host == "" || len(req.To) == 0 {
		return smtpErrBadArgs
	}
	caps := networkCaps{}
	if v, ok := h.caps.Load(m.Name()); ok {
		caps = v.(networkCaps)
	}
	if err := checkHost(ctx, req.Host, false, caps); err != nil {
		h.opts.Log.Warn("bot smtp denied", "module", m.Name(), "host", req.Host, "error", err)
		return errSSRF
	}
	out := h.smtpSendSync(ctx, req, caps)
	h.mu.Lock()
	h.nextHandle++
	handle := h.nextHandle
	h.mu.Unlock()
	h.responses.Store(handle, out)
	return handle
}

// smtpSendSync 执行 SMTP 会话并产出响应 JSON（host 侧 net/smtp）。
func (h *Host) smtpSendSync(ctx context.Context, req wireSMTPRequest, caps networkCaps) []byte {
	port := req.Port
	if port == 0 {
		port = 465
	}
	addr := net.JoinHostPort(req.Host, strconv.Itoa(port))
	host, _, _ := net.SplitHostPort(addr)
	msg := buildMIMEMessage(req.From, req.To, req.Subject, req.Body, req.HTML)

	dial := func() (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}
	if req.UseTLS || port == 465 {
		dial = func() (net.Conn, error) {
			var d net.Dialer
			raw, err := d.DialContext(ctx, "tcp", addr)
			if err != nil {
				return nil, err
			}
			tlsConn := tls.Client(raw, &tls.Config{ServerName: host})
			if err := tlsConn.HandshakeContext(ctx); err != nil {
				_ = raw.Close()
				return nil, err
			}
			return tlsConn, nil
		}
	}

	conn, err := dial()
	if err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP dial failed: %v", err))
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP client failed: %v", err))
	}
	defer client.Close()
	if err = client.Hello(host); err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP hello failed: %v", err))
	}
	if !req.UseTLS && port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return marshalSMTPResponse(0, fmt.Sprintf("STARTTLS failed: %v", err))
			}
		}
	}
	if ok, _ := client.Extension("AUTH"); ok {
		if err = client.Auth(smtp.PlainAuth("", req.Username, req.Password, host)); err != nil {
			return marshalSMTPResponse(0, fmt.Sprintf("SMTP auth failed: %v", err))
		}
	}
	if err = client.Mail(req.From); err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP mail from failed: %v", err))
	}
	for _, rcpt := range req.To {
		if err = client.Rcpt(rcpt); err != nil {
			return marshalSMTPResponse(0, fmt.Sprintf("SMTP rcpt failed: %v", err))
		}
	}
	w, err := client.Data()
	if err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP data failed: %v", err))
	}
	if _, err = w.Write([]byte(msg)); err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP write failed: %v", err))
	}
	if err = w.Close(); err != nil {
		return marshalSMTPResponse(0, fmt.Sprintf("SMTP data close failed: %v", err))
	}
	if err = client.Quit(); err != nil {
		// Quit 失败不算投递失败（邮件已接受）
		_ = err
	}
	return marshalSMTPResponse(200, "")
}

func marshalSMTPResponse(status int, errMsg string) []byte {
	var errPtr *string
	if errMsg != "" {
		e := errMsg
		errPtr = &e
	}
	out, _ := json.Marshal(wireSMTPResponse{Status: status, Error: errPtr})
	return out
}

func buildMIMEMessage(from string, to []string, subject, body string, html bool) string {
	contentType := "text/plain; charset=UTF-8"
	if html {
		contentType = "text/html; charset=UTF-8"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(to, ","))
	fmt.Fprintf(&b, "Subject: %s\r\n", subject)
	fmt.Fprintf(&b, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&b, "Content-Type: %s\r\n", contentType)
	b.WriteString("\r\n")
	b.WriteString(body)
	return b.String()
}
