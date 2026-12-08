package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNewAndArchive(t *testing.T) {
	now := time.Now().UTC()
	ch, err := NewChannel("01J", "u1", "ops", "webhook", map[string]any{"url": "https://x"}, now)
	require.NoError(t, err)
	require.Equal(t, StatusEnabled, ch.Status)
	require.NoError(t, ch.Update("ops2", map[string]any{"url": "https://y"}, now.Add(time.Second)))
	require.Equal(t, "ops2", ch.Name)
	ch.Archive(now.Add(2 * time.Second))
	require.Equal(t, StatusArchived, ch.Status)
	require.ErrorIs(t, ch.Update("x", nil, now), ErrDisabled)
}

func TestNewRejectsEmptyNameOrType(t *testing.T) {
	_, err := NewChannel("01J", "u1", "", "webhook", nil, time.Now())
	require.ErrorIs(t, err, ErrConfigInvalid)
	_, err = NewChannel("01J", "u1", "x", "", nil, time.Now())
	require.ErrorIs(t, err, ErrConfigInvalid)
}
