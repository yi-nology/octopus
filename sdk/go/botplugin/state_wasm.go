//go:build wasip1

package botplugin

import (
	"fmt"
	"unsafe"
)

//go:wasmimport octopus state_set
func hostStateSet(keyPtr, keyLen, valPtr, valLen uint32) int32

//go:wasmimport octopus state_get
func hostStateGet(keyPtr, keyLen, outPtr, outCap uint32) int32

const (
	stateMaxKey   = 512
	stateMaxValue = 8192
)

// StateSet 写入 host 进程内状态（按插件名隔离，重启即失）。
// 典型用途：receive 实例保存短生命周期回复凭证，供发送池实例读取。
func StateSet(key, value string) error {
	if key == "" || len(key) > stateMaxKey || len(value) > stateMaxValue {
		return fmt.Errorf("state key/value out of range")
	}
	kp := alloc(uint32(len(key)))
	copy(bytesAt(kp, uint32(len(key))), key)
	var vp uint32
	if len(value) > 0 {
		vp = alloc(uint32(len(value)))
		copy(bytesAt(vp, uint32(len(value))), value)
	}
	rc := hostStateSet(kp, uint32(len(key)), vp, uint32(len(value)))
	allocs.Delete(kp)
	if vp != 0 {
		allocs.Delete(vp)
	}
	if rc != 0 {
		return fmt.Errorf("state_set error %d", rc)
	}
	return nil
}

// StateGet 读取 host 进程内状态；不存在返回 ok=false。
func StateGet(key string) (string, bool) {
	if key == "" || len(key) > stateMaxKey {
		return "", false
	}
	kp := alloc(uint32(len(key)))
	copy(bytesAt(kp, uint32(len(key))), key)
	defer allocs.Delete(kp)

	buf := make([]byte, stateMaxValue)
	bp := uint32(uintptr(unsafe.Pointer(&buf[0])))
	n := hostStateGet(kp, uint32(len(key)), bp, stateMaxValue)
	if n <= 0 || int(n) > len(buf) {
		return "", false
	}
	return string(buf[:n]), true
}
