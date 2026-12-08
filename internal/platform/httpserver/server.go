package httpserver

import (
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func New(cfg config.ServerConfig) *server.Hertz {
	h := server.Default(
		server.WithHostPorts(cfg.Addr),
		server.WithReadTimeout(time.Duration(cfg.ReadTimeoutSec)*time.Second),
		server.WithWriteTimeout(time.Duration(cfg.WriteTimeoutSec)*time.Second),
	)
	h.Use(RequestID())
	return h
}
