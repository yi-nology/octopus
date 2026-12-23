package wasm

import (
	"context"
	"strings"

	"github.com/tetratelabs/wazero/api"
)

// state KV 是 host 进程内、按插件命名空间隔离的小型键值存储。
//
// 用途：把 receive 实例里拿到的短生命周期凭证（如微信 iLink 的逐消息
// context_token）桥接给发送池实例——两条路径不共享 guest 内存。
// 仅限进程内（重启即失），插件均为内置受信代码；不要存放跨租户长期秘密。
func (h *Host) stateSet(_ context.Context, m api.Module, keyPtr, keyLen, valPtr, valLen uint32) int32 {
	key, ok := m.Memory().Read(keyPtr, keyLen)
	if !ok || len(key) == 0 || len(key) > 512 || valLen > 8192 {
		return errBadArgs
	}
	val, ok := m.Memory().Read(valPtr, valLen)
	if !ok {
		return errBadArgs
	}
	h.kv.Store(stateKey(m.Name(), string(key)), string(val))
	return 0
}

func (h *Host) stateGet(_ context.Context, m api.Module, keyPtr, keyLen, outPtr, outCap uint32) int32 {
	key, ok := m.Memory().Read(keyPtr, keyLen)
	if !ok || len(key) == 0 || len(key) > 512 {
		return errBadArgs
	}
	v, ok := h.kv.Load(stateKey(m.Name(), string(key)))
	if !ok {
		return 0
	}
	s := v.(string)
	if uint32(len(s)) > outCap {
		return errTooLarge
	}
	if len(s) > 0 && !m.Memory().Write(outPtr, []byte(s)) {
		return errBadArgs
	}
	return int32(len(s))
}

// pluginKey 实例名形如 "weixin_claw/3" 或 "weixin_claw/receive-..."，归属边界是插件名。
// state KV 与 WS handle 跨实例共享（receive 实例打开、发送池实例复用），必须按插件隔离。
func pluginKey(moduleName string) string {
	if i := strings.IndexByte(moduleName, '/'); i >= 0 {
		return moduleName[:i]
	}
	return moduleName
}

// stateKey 按插件名隔离。
func stateKey(moduleName, key string) string {
	return pluginKey(moduleName) + "\x00" + key
}
