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
	if size == 0 {
		return 0
	}
	buf := make([]byte, size)
	ptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	allocs.Store(ptr, buf)
	return ptr
}

func bytesAt(ptr, size uint32) []byte {
	if size == 0 {
		return nil
	}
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
	if active == nil {
		return retJSON(core.Manifest{})
	}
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

//go:wasmexport bot_receive
func botReceive(ptr, size uint32) uint64 {
	var req core.ReceiveRequest
	if err := json.Unmarshal(bytesAt(ptr, size), &req); err != nil {
		return retJSON(core.ReceiveResponse{Error: &core.PluginError{Code: "invalid_json", Message: err.Error()}})
	}
	return retJSON(HandleReceive(req))
}

//go:wasmexport bot_free
func botFree(ptr, size uint32) {
	allocs.Delete(ptr)
}
