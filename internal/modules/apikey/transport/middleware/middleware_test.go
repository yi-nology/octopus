package middleware

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/stretchr/testify/require"
)

func TestCredentialFromFallbackAndCaseInsensitiveBearer(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("X-API-Key", "   ")
	c.Request.Header.Set("Authorization", "bearer ok_abcdef0123456789")
	require.Equal(t, "ok_abcdef0123456789", credentialFrom(c))

	c2 := app.NewContext(0)
	c2.Request.Header.Set("X-API-Key", "  ok_preferred  ")
	c2.Request.Header.Set("Authorization", "Bearer ok_other")
	require.Equal(t, "ok_preferred", credentialFrom(c2))

	c3 := app.NewContext(0)
	c3.Request.Header.Set("Authorization", "Bearer not-a-key")
	require.Equal(t, "", credentialFrom(c3))
}
