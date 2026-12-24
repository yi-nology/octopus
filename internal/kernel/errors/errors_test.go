package kerrors

import (
	stderrors "errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWrapAndHTTPStatus(t *testing.T) {
	base := stderrors.New("db down")
	err := Wrap(CodeInternal, "query failed", base)
	require.Equal(t, 500, HTTPStatus(CodeOf(err)))
	require.True(t, stderrors.Is(err, base))
	require.Equal(t, CodeInternal, CodeOf(stderrors.New("x")))
}

func TestStatusMappings(t *testing.T) {
	require.Equal(t, 400, HTTPStatus(CodeChannelConfigInvalid))
	require.Equal(t, 401, HTTPStatus(CodeUnauthenticated))
	require.Equal(t, 403, HTTPStatus(CodePermissionDenied))
	require.Equal(t, 404, HTTPStatus(CodeChannelNotFound))
	require.Equal(t, 409, HTTPStatus(CodeIdempotencyConflict))
	require.Equal(t, 429, HTTPStatus(CodeRateLimited))
	require.Equal(t, 503, HTTPStatus(CodeNotReady))
}
