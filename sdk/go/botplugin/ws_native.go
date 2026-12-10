//go:build !wasip1

package botplugin

import (
	"errors"
	"time"
)

var errWSNative = errors.New("websocket host imports are only available in wasm builds")

// WebSocket host imports 只在 wasm 构建可用；原生单测覆盖 webhook/HTTP 路径。
type WSRequest struct {
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	AllowLoopback bool              `json:"allow_loopback,omitempty"`
}

func WSOpen(WSRequest) (int32, error) {
	return 0, errWSNative
}

func WSRead(int32, time.Duration) ([]byte, error) {
	return nil, errWSNative
}

func WSWrite(int32, []byte) error {
	return errWSNative
}

func WSClose(int32) {}
