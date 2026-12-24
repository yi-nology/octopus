package spa

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

// NoRoute 下的 API 路径必须回统一 JSON 包络 404（而非 Hertz 默认纯文本）。
// 非 API 路径回 SPA（或未构建时的提示），绝不出现包络 404。
func TestNoRouteAPIEnvelope(t *testing.T) {
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.NoRoute(Handler())

	resp := ut.PerformRequest(h.Engine, "GET", "/api/v1/nope", nil)
	require.Equal(t, 404, resp.Code)
	require.Contains(t, resp.Body.String(), `"code":"not_found"`)
	require.Contains(t, resp.Body.String(), `"request_id"`)

	resp = ut.PerformRequest(h.Engine, "GET", "/assets/missing.js", nil)
	require.Equal(t, 404, resp.Code, "missing hashed asset must not fall back to index.html")
	require.NotContains(t, resp.Body.String(), `"code":"not_found"`,
		"static path must not use the API envelope")
	require.NotContains(t, resp.Body.String(), "<html")
}
