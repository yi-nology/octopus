package httpserver

import (
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/yi-nology/octopus/internal/platform/config"
)

func New(cfg config.ServerConfig) *server.Hertz {
	// 直接构造配置（测试/嵌入方）可能留零值；零超时会禁用读写超时，这里回退到默认 30s。
	if cfg.ReadTimeoutSec <= 0 {
		cfg.ReadTimeoutSec = 30
	}
	if cfg.WriteTimeoutSec <= 0 {
		cfg.WriteTimeoutSec = 30
	}
	maxBodyMB := cfg.MaxRequestBodyMB
	if maxBodyMB <= 0 {
		maxBodyMB = 8 // 上传附件（媒体 5MiB → multipart 头部余量）；与 WASM 出站上限对齐
	}
	if maxBodyMB > 128 {
		maxBodyMB = 128
	}
	h := server.Default(
		server.WithHostPorts(cfg.Addr),
		server.WithMaxRequestBodySize(maxBodyMB<<20),
		server.WithReadTimeout(time.Duration(cfg.ReadTimeoutSec)*time.Second),
		server.WithWriteTimeout(time.Duration(cfg.WriteTimeoutSec)*time.Second),
	)
	h.Use(RequestID())
	return h
}
