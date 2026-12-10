package wasm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tetratelabs/wazero/api"
)

func decodeReturn(v uint64) (ptr, size uint32) {
	return uint32(v >> 32), uint32(v)
}

func (h *Host) callJSON(ctx context.Context, mod api.Module, fn string, payload []byte) ([]byte, error) {
	return h.callJSONTimeout(ctx, mod, fn, payload, h.opts.CallTimeout)
}

// callJSONTimeout 与 callJSON 相同，但显式指定 guest 调用预算（receive 长轮询用）。
func (h *Host) callJSONTimeout(ctx context.Context, mod api.Module, fn string, payload []byte,
	timeout time.Duration,
) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	alloc := mod.ExportedFunction("bot_alloc")
	free := mod.ExportedFunction("bot_free")
	fnRef := mod.ExportedFunction(fn)
	if alloc == nil || free == nil || fnRef == nil {
		return nil, fmt.Errorf("missing export %s", fn)
	}

	var args []uint64
	if payload != nil {
		res, err := alloc.Call(cctx, uint64(len(payload)))
		if err != nil {
			return nil, err
		}
		ptr := uint32(res[0])
		if ptr == 0 && len(payload) > 0 {
			return nil, fmt.Errorf("bot_alloc returned 0")
		}
		if !mod.Memory().Write(ptr, payload) {
			return nil, fmt.Errorf("guest memory write failed")
		}
		defer func() { _, _ = free.Call(context.Background(), uint64(ptr), uint64(len(payload))) }()
		args = []uint64{uint64(ptr), uint64(len(payload))}
	}
	out, err := fnRef.Call(cctx, args...)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s returned no value", fn)
	}
	ptr, size := decodeReturn(out[0])
	if size == 0 {
		return nil, nil
	}
	buf, ok := mod.Memory().Read(ptr, size)
	if !ok {
		return nil, fmt.Errorf("guest memory read failed")
	}
	cp := append([]byte(nil), buf...)
	_, _ = free.Call(context.Background(), uint64(ptr), uint64(size))
	return cp, nil
}

func marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
