package httpserver

import (
	stderrors "errors"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/stretchr/testify/require"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
)

func TestFailMapsDomainError(t *testing.T) {
	c := app.NewContext(0)
	Fail(c, kerrors.New(kerrors.CodeChannelNotFound, "not found"))
	require.Equal(t, 404, c.Response.StatusCode())
	require.JSONEq(t, `{"data":null,"error":{"code":"channel_not_found","message":"not found"},"request_id":""}`, string(c.Response.Body()))
}

func TestFailUnknownIsInternal(t *testing.T) {
	c := app.NewContext(0)
	Fail(c, stderrors.New("boom"))
	require.Equal(t, 500, c.Response.StatusCode())
	require.Contains(t, string(c.Response.Body()), `"code":"internal"`)
}

func TestOKEnvelope(t *testing.T) {
	c := app.NewContext(0)
	OK(c, map[string]string{"x": "y"})
	require.Equal(t, 200, c.Response.StatusCode())
	require.JSONEq(t, `{"data":{"x":"y"},"error":null,"request_id":""}`, string(c.Response.Body()))
}
