package httpserver

import (
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/stretchr/testify/require"
)

func TestRequestIDValidation(t *testing.T) {
	h := RequestID()
	// 合法 ID 原样透传
	c := app.NewContext(0)
	c.Request.Header.Set("X-Request-Id", "req-123")
	h(nil, c)
	v, _ := c.Get("request_id")
	require.Equal(t, "req-123", v)
	require.Equal(t, "req-123", string(c.Response.Header.Peek("X-Request-Id")))

	// 超长 / 控制字符 → 替换为 ULID（26 字符）
	for _, bad := range []string{strings.Repeat("a", maxRequestIDLen+1), "bad\x01id", ""} {
		c := app.NewContext(0)
		c.Request.Header.Set("X-Request-Id", bad)
		h(nil, c)
		v, _ := c.Get("request_id")
		require.Len(t, v.(string), 26, "invalid request id must be replaced by ULID")
		require.Len(t, string(c.Response.Header.Peek("X-Request-Id")), 26)
	}
}
