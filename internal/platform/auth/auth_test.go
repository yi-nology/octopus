package auth

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/platform/config"
)

func TestGatewayHeadersAndAdmin(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetRequestURI("/api/v1/channels")
	c.Request.Header.Set("X-Auth-User-Id", "u1")
	c.Request.Header.Set("X-Auth-Username", "alice")
	c.Request.Header.Set("X-Auth-Role-Ids", "2,1")
	Middleware(config.AuthConfig{AdminRoleIDs: []string{"1"}})(nil, c)
	id := From(c)
	require.Equal(t, "u1", id.UserID)
	require.Equal(t, "alice", id.Username)
	require.True(t, id.IsAdmin)
}

func TestDevFallback(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetRequestURI("/api/v1/channels")
	Middleware(config.AuthConfig{DevUserID: "dev"})(nil, c)
	require.Equal(t, "dev", From(c).UserID)
}

func TestMissingIdentityRejected(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetRequestURI("/api/v1/channels")
	Middleware(config.AuthConfig{})(nil, c)
	require.Equal(t, 401, c.Response.StatusCode())
}

// 静态资源与方言入站免身份；管理面（/ingests）必须仍要身份。
func TestStaticAndDialectPathsSkipIdentity(t *testing.T) {
	for _, p := range []string{"/", "/inbox", "/assets/app.js", "/openapi.yaml",
		"/api/v1/ingest-ntfy/tok", "/api/v1/ingest-slack/tok"} {
		c := app.NewContext(0)
		c.Request.SetRequestURI(p)
		Middleware(config.AuthConfig{})(nil, c)
		require.NotEqual(t, 401, c.Response.StatusCode(), p)
	}
	for _, p := range []string{"/api/v1/ingests", "/api/v1/channels", "/api/v1/sends"} {
		c := app.NewContext(0)
		c.Request.SetRequestURI(p)
		Middleware(config.AuthConfig{})(nil, c)
		require.Equal(t, 401, c.Response.StatusCode(), p)
	}
}

func TestHealthPathSkipsIdentity(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetRequestURI("/healthz")
	Middleware(config.AuthConfig{})(nil, c)
	require.NotEqual(t, 401, c.Response.StatusCode())
}

// 未规范化路径可能命中免鉴权前缀（ingest/ingest-/ext）后落到管理路由，必须 400 拒绝。
func TestUnnormalizedPathRejected(t *testing.T) {
	for _, p := range []string{
		"/api/v1/ingest/../channels",
		"/api/v1/ingest-ntfy/tok/../channels",
		"/api/v1/ext/../apikeys",
		"//api/v1/channels",
		"/api/v1/ingest/%2e%2e/channels",
		"/api/v1/ingest/%2f%2fchannels",
	} {
		c := app.NewContext(0)
		c.Request.SetRequestURI(p)
		Middleware(config.AuthConfig{})(nil, c)
		require.Equal(t, 400, c.Response.StatusCode(), p)
	}
}

func TestRolesTrimmedAndEmptyFiltered(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetRequestURI("/api/v1/channels")
	c.Request.Header.Set("X-Auth-User-Id", "u1")
	c.Request.Header.Set("X-Auth-Role-Ids", " , 2 ,, 1 ")
	Middleware(config.AuthConfig{AdminRoleIDs: []string{"1"}})(nil, c)
	id := From(c)
	require.Equal(t, []string{"2", "1"}, id.Roles)
	require.True(t, id.IsAdmin)
}
