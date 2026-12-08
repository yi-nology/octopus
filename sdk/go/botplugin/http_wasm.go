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
func hostHTTPResponseRead(handle int32, ptr, capacity uint32) uint32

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
	if req.TimeoutMS == 0 {
		req.TimeoutMS = int((30 * time.Second) / time.Millisecond)
	}
	wire := wireReq{
		Method: req.Method, URL: req.URL, Headers: req.Headers,
		BodyBase64: base64.StdEncoding.EncodeToString(req.Body), TimeoutMS: req.TimeoutMS,
		AllowLoopback: req.AllowLoopback,
	}
	raw, _ := json.Marshal(wire)
	ptr := alloc(uint32(len(raw)))
	copy(bytesAt(ptr, uint32(len(raw))), raw)
	handle := hostHTTPRequest(ptr, uint32(len(raw)))
	allocs.Delete(ptr)
	if handle < 0 {
		return HTTPResponse{}, fmt.Errorf("host http error %d", handle)
	}
	defer hostHTTPResponseClose(handle)

	n := hostHTTPResponseLen(handle)
	if n == 0 {
		return HTTPResponse{}, fmt.Errorf("empty host response")
	}
	buf := make([]byte, n)
	bptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	if got := hostHTTPResponseRead(handle, bptr, n); got != n {
		return HTTPResponse{}, fmt.Errorf("short host read")
	}
	var wr wireResp
	if err := json.Unmarshal(buf, &wr); err != nil {
		return HTTPResponse{}, err
	}
	if wr.Error != nil {
		return HTTPResponse{}, fmt.Errorf("%s", *wr.Error)
	}
	body, _ := base64.StdEncoding.DecodeString(wr.BodyBase64)
	return HTTPResponse{Status: wr.Status, Headers: wr.Headers, Body: body}, nil
}

func Log(level int, msg string) {
	ptr := alloc(uint32(len(msg)))
	copy(bytesAt(ptr, uint32(len(msg))), msg)
	hostLog(uint32(level), ptr, uint32(len(msg)))
	allocs.Delete(ptr)
}

func Now() time.Time { return time.UnixMilli(hostNowMS()).UTC() }
