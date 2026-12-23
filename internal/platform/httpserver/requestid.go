package httpserver

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/oklog/ulid/v2"
)

const maxRequestIDLen = 128

func RequestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := string(c.Request.Header.Peek("X-Request-Id"))
		if !validRequestID(id) {
			id = ulid.Make().String()
		}
		c.Set("request_id", id)
		c.Response.Header.Set("X-Request-Id", id)
		c.Next(ctx)
	}
}

// validRequestID 客户端传入的 X-Request-Id 只接受 1..128 字节可见 ASCII，
// 防超长/控制字符进入日志与响应头（不合法则换发 ULID）。
func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x20 || id[i] == 0x7f {
			return false
		}
	}
	return true
}
