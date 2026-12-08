package auth

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func TestGatewayHeadersAndAdmin(t *testing.T) {
	c := app.NewContext(0)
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
	Middleware(config.AuthConfig{DevUserID: "dev"})(nil, c)
	require.Equal(t, "dev", From(c).UserID)
}

func TestMissingIdentityRejected(t *testing.T) {
	c := app.NewContext(0)
	Middleware(config.AuthConfig{})(nil, c)
	require.Equal(t, 401, c.Response.StatusCode())
}

func TestHealthPathSkipsIdentity(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetRequestURI("/healthz")
	Middleware(config.AuthConfig{})(nil, c)
	require.NotEqual(t, 401, c.Response.StatusCode())
}
