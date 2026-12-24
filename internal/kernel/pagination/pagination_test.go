package pagination

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewBounds(t *testing.T) {
	p := New(0, 0)
	require.Equal(t, 1, p.Page)
	require.Equal(t, 20, p.Size)

	p = New(2, 999)
	require.Equal(t, 200, p.Size)
	require.Equal(t, 200, p.Offset())

	// 巨页参数不能溢出为负 offset
	p = New(int(^uint(0)>>1), 200)
	require.Equal(t, maxPage, p.Page)
	require.Greater(t, p.Offset(), 0)
}
