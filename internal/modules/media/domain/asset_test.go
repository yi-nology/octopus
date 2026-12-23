package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateUpload(t *testing.T) {
	require.NoError(t, ValidateUpload("ok.txt", "text/plain", 10))
	require.NoError(t, ValidateUpload("ok.txt", "", 10))
	require.Error(t, ValidateUpload("", "text/plain", 10))
	require.Error(t, ValidateUpload("dir/ok.txt", "text/plain", 10))
	require.Error(t, ValidateUpload("..", "text/plain", 10))
	require.Error(t, ValidateUpload(".", "text/plain", 10))
	require.Error(t, ValidateUpload(strings.Repeat("a", 256), "text/plain", 10))
	require.Error(t, ValidateUpload("ok.txt", "text/plain\r\nX-Evil: 1", 10))
	require.Error(t, ValidateUpload("ok.txt", strings.Repeat("a", 129), 10))
	require.Error(t, ValidateUpload("ok.txt", "text/plain", 0))
	require.Error(t, ValidateUpload("ok.txt", "text/plain", MaxSize+1))
}
