package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func at(hour, min int) time.Time {
	return time.Date(2026, 12, 9, hour, min, 0, 0, time.UTC)
}

func TestInQuietWindow(t *testing.T) {
	normal := &Preference{QuietStartMin: 8 * 60, QuietEndMin: 18 * 60}
	require.True(t, normal.InQuietWindow(at(9, 0)))
	require.False(t, normal.InQuietWindow(at(20, 0)))

	overnight := &Preference{QuietStartMin: 22 * 60, QuietEndMin: 8 * 60}
	require.True(t, overnight.InQuietWindow(at(23, 30)))
	require.True(t, overnight.InQuietWindow(at(6, 0)))
	require.False(t, overnight.InQuietWindow(at(12, 0)))

	disabled := &Preference{QuietStartMin: 0, QuietEndMin: 0}
	require.False(t, disabled.InQuietWindow(at(3, 0)))
}

func TestSourceAllowed(t *testing.T) {
	p := &Preference{Sources: []string{"prometheus"}}
	require.True(t, p.SourceAllowed("prometheus"))
	require.False(t, p.SourceAllowed("agent"))
	all := &Preference{}
	require.True(t, all.SourceAllowed("agent"))
}
