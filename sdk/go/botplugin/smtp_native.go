//go:build !wasip1

package botplugin

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTPDo native 实现（net/smtp）：供 email bot 原生单测与本地调试使用；
// 明文连接服务端支持时升级 STARTTLS，UseTLS 走隐式 TLS（465）。
func SMTPDo(req SMTPRequest) (SMTPResponse, error) {
	port := req.Port
	if port == 0 {
		port = 465
	}
	addr := net.JoinHostPort(req.Host, strconv.Itoa(port))
	host, _, _ := net.SplitHostPort(addr)

	msg := buildMIME(req.From, req.To, req.Subject, req.Body, req.HTML)

	dial := func() (net.Conn, error) {
		return net.DialTimeout("tcp", addr, 10*time.Second)
	}
	if req.UseTLS || port == 465 {
		return sendOverConn(func() (net.Conn, error) {
			raw, err := dial()
			if err != nil {
				return nil, err
			}
			tlsConn := tls.Client(raw, &tls.Config{ServerName: host})
			if err := tlsConn.Handshake(); err != nil {
				_ = raw.Close()
				return nil, err
			}
			return tlsConn, nil
		}, host, req, msg, false)
	}
	return sendOverConn(dial, host, req, msg, true)
}

func buildMIME(from string, to []string, subject, body string, html bool) string {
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

func sendOverConn(dial func() (net.Conn, error), host string, req SMTPRequest, msg string, tryStartTLS bool) (SMTPResponse, error) {
	conn, err := dial()
	if err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP dial failed: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP client failed: %w", err)
	}
	defer client.Close()
	if err = client.Hello(host); err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP hello failed: %w", err)
	}
	if tryStartTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return SMTPResponse{}, fmt.Errorf("STARTTLS failed: %w", err)
			}
		}
	}
	if ok, _ := client.Extension("AUTH"); ok {
		if err = client.Auth(smtp.PlainAuth("", req.Username, req.Password, host)); err != nil {
			return SMTPResponse{}, fmt.Errorf("SMTP auth failed: %w", err)
		}
	}
	if err = client.Mail(req.From); err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP mail from failed: %w", err)
	}
	for _, rcpt := range req.To {
		if err = client.Rcpt(rcpt); err != nil {
			return SMTPResponse{}, fmt.Errorf("SMTP rcpt failed: %w", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP data failed: %w", err)
	}
	if _, err = w.Write([]byte(msg)); err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP write failed: %w", err)
	}
	if err = w.Close(); err != nil {
		return SMTPResponse{}, fmt.Errorf("SMTP data close failed: %w", err)
	}
	return SMTPResponse{Status: 200}, client.Quit()
}
