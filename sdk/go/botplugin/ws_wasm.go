//go:build wasip1

package botplugin

import (
	"encoding/json"
	"fmt"
	"time"
	"unsafe"
)

//go:wasmimport octopus ws_open
func hostWSOpen(ptr, size uint32) int32

//go:wasmimport octopus ws_read
func hostWSRead(handle int32, timeoutMS, outPtr, outCap uint32) int32

//go:wasmimport octopus ws_write
func hostWSWrite(handle int32, ptr, size uint32) int32

//go:wasmimport octopus ws_close
func hostWSClose(handle int32)

type WSRequest struct {
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	AllowLoopback bool              `json:"allow_loopback,omitempty"`
}

const wsReadMax = 256 << 10

// WSOpen 建立一条 host 侧 WebSocket 连接，返回 handle（>0）。
func WSOpen(req WSRequest) (int32, error) {
	raw, _ := json.Marshal(req)
	ptr := alloc(uint32(len(raw)))
	copy(bytesAt(ptr, uint32(len(raw))), raw)
	h := hostWSOpen(ptr, uint32(len(raw)))
	allocs.Delete(ptr)
	if h <= 0 {
		return 0, fmt.Errorf("ws_open error %d", h)
	}
	return h, nil
}

// WSRead 等待下一条消息；超时返回 (nil, nil)，连接断开返回错误。
func WSRead(handle int32, timeout time.Duration) ([]byte, error) {
	buf := make([]byte, wsReadMax)
	bp := uint32(uintptr(unsafe.Pointer(&buf[0])))
	n := hostWSRead(handle, uint32(timeout/time.Millisecond), bp, wsReadMax)
	switch {
	case n == 0:
		return nil, nil
	case n < 0:
		return nil, fmt.Errorf("ws_read error %d", n)
	}
	out := make([]byte, int(n))
	copy(out, buf[:n])
	return out, nil
}

// WSWrite 发送一条文本消息。
func WSWrite(handle int32, data []byte) error {
	var ptr uint32
	if len(data) > 0 {
		ptr = alloc(uint32(len(data)))
		copy(bytesAt(ptr, uint32(len(data))), data)
	}
	rc := hostWSWrite(handle, ptr, uint32(len(data)))
	if ptr != 0 {
		allocs.Delete(ptr)
	}
	if rc != 0 {
		return fmt.Errorf("ws_write error %d", rc)
	}
	return nil
}

// WSClose 关闭连接（幂等）。
func WSClose(handle int32) { hostWSClose(handle) }
