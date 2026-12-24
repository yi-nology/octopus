package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTemplateFieldLimits(t *testing.T) {
	now := time.Now().UTC()
	_, err := NewTemplate("01J", "u1", strings.Repeat("名", maxNameRunes+1), "", "hi", nil, now)
	require.ErrorIs(t, err, ErrConfigInvalid)

	_, err = NewTemplate("01J", "u1", "name", strings.Repeat("述", maxDescriptionRunes+1), "hi", nil, now)
	require.ErrorIs(t, err, ErrConfigInvalid)

	_, err = NewTemplate("01J", "u1", "name", "", strings.Repeat("x", maxContentBytes+1), nil, now)
	require.ErrorIs(t, err, ErrConfigInvalid)

	// 边界值本身合法
	tpl, err := NewTemplate("01J", "u1", strings.Repeat("名", maxNameRunes),
		strings.Repeat("述", maxDescriptionRunes), strings.Repeat("x", maxContentBytes), nil, now)
	require.NoError(t, err)
	require.ErrorIs(t, tpl.Update("name", "", strings.Repeat("x", maxContentBytes+1), nil, now), ErrConfigInvalid)
}

func TestVariablesNormalizedAndValidated(t *testing.T) {
	now := time.Now().UTC()
	tpl, err := NewTemplate("01J", "u1", "name", "", "{{.a}} {{.b}}", []string{" a ", "a", "b", ""}, now)
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b"}, tpl.Variables)

	_, err = NewTemplate("01J", "u1", "name", "", "hi", []string{"bad-name"}, now)
	require.ErrorIs(t, err, ErrConfigInvalid)
	require.ErrorIs(t, tpl.Update("name", "", "hi", []string{"1abc"}, now), ErrConfigInvalid)
}
