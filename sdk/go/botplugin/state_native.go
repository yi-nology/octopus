//go:build !wasip1

package botplugin

import (
	"fmt"
	"sync"
)

// 原生构建（bot 单测）用进程内 map 模拟 host state KV。
var nativeState sync.Map

func StateSet(key, value string) error {
	if key == "" || len(key) > 512 || len(value) > 8192 {
		return fmt.Errorf("state key/value out of range")
	}
	nativeState.Store(key, value)
	return nil
}

func StateGet(key string) (string, bool) {
	v, ok := nativeState.Load(key)
	if !ok {
		return "", false
	}
	return v.(string), true
}
