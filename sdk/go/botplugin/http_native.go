//go:build !wasip1

package botplugin

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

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

func HTTPDo(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	timeout := 30 * time.Second
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hreq, err := http.NewRequestWithContext(cctx, req.Method, req.URL, strings.NewReader(string(req.Body)))
	if err != nil {
		return HTTPResponse{}, err
	}
	for k, v := range req.Headers {
		hreq.Header.Set(k, v)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(hreq)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return HTTPResponse{}, err
	}
	headers := map[string]string{}
	for k := range resp.Header {
		headers[k] = resp.Header.Get(k)
	}
	return HTTPResponse{Status: resp.StatusCode, Headers: headers, Body: body}, nil
}

func Log(level int, msg string) {}

func Now() time.Time { return time.Now().UTC() }
