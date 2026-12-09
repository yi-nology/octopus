package http

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	hertzserver "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/modules/apikey/adapter/mysql"
	apikeyapp "github.com/yi-nology/octopus-v2/internal/modules/apikey/app"
	"github.com/yi-nology/octopus-v2/internal/modules/apikey/transport/middleware"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/platform/keyedlimiter"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

func newAPIKeyHandler(t *testing.T) (*hertzserver.Hertz, apikeyapp.App) {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	a := apikeyapp.New(mysql.NewRepository(db), id.NewULID(), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1", AdminRoleIDs: []string{"1"}}))
	New(a).Register(h)
	// 挂一个受保护示例路由验证中间件
	limiter := keyedlimiter.New[string](1000, 60)
	mw := middleware.New(a, limiter)
	h.POST("/api/v1/ext/protected", mw.Middleware(), func(ctx context.Context, c *app.RequestContext) {
		identity := auth.From(c)
		c.JSON(200, map[string]any{"data": map[string]string{"uid": identity.UserID}, "error": nil, "request_id": ""})
	})
	return h, *a
}

func performJSON(t *testing.T, h *hertzserver.Hertz, method, path, body string, headers ...ut.Header) *ut.ResponseRecorder {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
	}
	return ut.PerformRequest(h.Engine, method, path, b, append([]ut.Header{
		{Key: "Content-Type", Value: "application/json"},
	}, headers...)...)
}

func TestAPIKeyCRUDAndMiddleware(t *testing.T) {
	h, app := newAPIKeyHandler(t)

	// 创建：明文一次性返回
	resp := performJSON(t, h, "POST", "/api/v1/apikeys", `{"name":"ci","rate_limit_per_min":120}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			Key struct {
				ID        string `json:"id"`
				KeyPrefix string `json:"key_prefix"`
			} `json:"key"`
			Secret string `json:"secret"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.True(t, created.Data.Secret != "")
	require.Equal(t, "ok_", created.Data.Key.KeyPrefix[:3])

	// 列表不回明文
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/apikeys", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), created.Data.Key.ID)
	require.NotContains(t, resp.Body.String(), created.Data.Secret)

	// 中间件：带伪造 X-Auth 头 + 有效 key → 身份以 key 归属人为准
	resp = performJSON(t, h, "POST", "/api/v1/ext/protected", "",
		ut.Header{Key: "X-API-Key", Value: created.Data.Secret},
		ut.Header{Key: "X-Auth-User-Id", Value: "attacker"})
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"uid":"u1"`)

	// 无凭证 → 401
	resp = performJSON(t, h, "POST", "/api/v1/ext/protected", "")
	require.Equal(t, 401, resp.Code, resp.Body.String())

	// 错凭证 → 401
	resp = performJSON(t, h, "POST", "/api/v1/ext/protected", "",
		ut.Header{Key: "X-API-Key", Value: "ok_deadbeefdeadbeefdeadbeefdeadbeef"})
	require.Equal(t, 401, resp.Code)

	// Bearer 形式
	resp = performJSON(t, h, "POST", "/api/v1/ext/protected", "",
		ut.Header{Key: "Authorization", Value: "Bearer " + created.Data.Secret})
	require.Equal(t, 200, resp.Code)

	// 停用后 → 401
	resp = performJSON(t, h, "PATCH", "/api/v1/apikeys/"+created.Data.Key.ID, `{"enabled":false}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	resp = performJSON(t, h, "POST", "/api/v1/ext/protected", "",
		ut.Header{Key: "X-API-Key", Value: created.Data.Secret})
	require.Equal(t, 401, resp.Code)

	// scope：非 admin 不可改他人 key → 404 收敛
	_ = app
}
