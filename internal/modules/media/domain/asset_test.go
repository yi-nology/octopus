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
	require.Error(t, ValidateUpload("a\x00b.txt", "text/plain", 10))
	require.Error(t, ValidateUpload("a\tb.txt", "text/plain", 10))
	require.Error(t, ValidateUpload(`C:\evil.txt`, "text/plain", 10))
	require.Error(t, ValidateUpload("ok.txt", "not a mime", 10))
	require.NoError(t, ValidateUpload("  ok.txt  ", "  ", 10))
}

func TestNormalizeContentType(t *testing.T) {
	ct, err := NormalizeContentType("  ")
	require.NoError(t, err)
	require.Equal(t, "application/octet-stream", ct)
	ct, err = NormalizeContentType("text/plain; charset=utf-8")
	require.NoError(t, err)
	require.Equal(t, "text/plain; charset=utf-8", ct)
	_, err = NormalizeContentType("text/plain\r\nX: 1")
	require.Error(t, err)
	_, err = NormalizeContentType("bad type")
	require.Error(t, err)
}
