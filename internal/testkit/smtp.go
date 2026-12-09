package testkit

import (
	"bufio"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// SMTPServer 进程内最小 SMTP 服务（EHLO/MAIL/RCPT/DATA/QUIT），供 email 链路测试。
type SMTPServer struct {
	ln       net.Listener
	mu       sync.Mutex
	Messages []string
	Addrs    []string
}

func NewSMTPServer(t *testing.T) *SMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("smtp listen: %v", err)
	}
	s := &SMTPServer{ln: ln}
	t.Cleanup(func() { _ = ln.Close() })
	go s.serve()
	return s
}

func (s *SMTPServer) Port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

func (s *SMTPServer) HostPort() string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(s.Port()))
}

func (s *SMTPServer) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Messages)
}

func (s *SMTPServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *SMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	w := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	w("220 test ESMTP")
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	inData := false
	var msg strings.Builder
	var from string
	var rcpts []string
	for sc.Scan() {
		line := sc.Text()
		if inData {
			if line == "." {
				s.mu.Lock()
				s.Messages = append(s.Messages, msg.String())
				s.Addrs = append(s.Addrs, from+" -> "+strings.Join(rcpts, ","))
				s.mu.Unlock()
				inData = false
				msg.Reset()
				from = ""
				rcpts = nil
				w("250 OK stored")
				continue
			}
			// dot-stuffing 反解
			if strings.HasPrefix(line, "..") {
				line = line[1:]
			}
			msg.WriteString(line + "\r\n")
			continue
		}
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			w("250-test ESMTP\r\n250-AUTH PLAIN\r\n250 OK")
		case strings.HasPrefix(cmd, "AUTH"):
			w("235 2.7.0 Accepted")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			from = between(line, "MAIL FROM:", ">")
			w("250 OK")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			rcpts = append(rcpts, between(line, "RCPT TO:", ">"))
			w("250 OK")
		case cmd == "DATA":
			inData = true
			w("354 go ahead")
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("250 OK")
		}
	}
}

func between(line, prefix, _ string) string {
	v := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	v = strings.Trim(v, "<>")
	return v
}
