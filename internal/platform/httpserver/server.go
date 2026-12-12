package httpserver

import (
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/yi-nology/octopus/internal/platform/config"
)

func New(cfg config.ServerConfig) *server.Hertz {
	h := server.Default(
		server.WithHostPorts(cfg.Addr),
		// 上传附件（媒体 5MiB → multipart 头部余量）；与 WASM 出站 8MiB 上限对齐
		server.WithMaxRequestBodySize(8<<20),
		server.WithReadTimeout(time.Duration(cfg.ReadTimeoutSec)*time.Second),
		server.WithWriteTimeout(time.Duration(cfg.WriteTimeoutSec)*time.Second),
	)
	h.Use(RequestID())
	return h
}
