package botplugin

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func testManifest() Manifest {
	return Manifest{
		APIVersion: APIV1, ABIVersion: 1, Name: "webhook",
		Capabilities: Capabilities{Send: true, Network: []string{"public"}},
		Config: []ConfigField{
			{Key: "url", Type: "string", Required: true},
			{Key: "secret", Type: "password"},
			{Key: "headers", Type: "json"},
			{Key: "mode", Type: "select", Options: []string{"a", "b"}},
			{Key: "count", Type: "number"},
			{Key: "enabled", Type: "boolean"},
		},
		SecretFields: []string{"secret"},
	}
}

func TestManifestValidateAndConfig(t *testing.T) {
	m := testManifest()
	require.NoError(t, m.Validate())
	require.Error(t, m.ValidateConfig(map[string]any{}))
	require.NoError(t, m.ValidateConfig(map[string]any{
		"url": "https://example.com", "headers": map[string]any{"X": "1"},
		"mode": "a", "count": float64(1), "enabled": true,
	}))
	require.Error(t, m.ValidateConfig(map[string]any{"url": "https://x", "mode": "c"}))
	require.Error(t, m.ValidateConfig(map[string]any{"url": "https://x", "count": "1"}))
}

func TestManifestRejectsBadShape(t *testing.T) {
	m := testManifest()
	m.ABIVersion = 2
	require.Error(t, m.Validate())

	m = testManifest()
	m.Name = "Bad-Name"
	require.Error(t, m.Validate())

	m = testManifest()
	m.Config = append(m.Config, ConfigField{Key: "weird", Type: "xml"})
	require.Error(t, m.Validate())

	m = testManifest()
	m.SecretFields = []string{"missing"}
	require.Error(t, m.Validate())
}

func TestIsSecret(t *testing.T) {
	m := testManifest()
	require.True(t, m.IsSecret("secret"))
	require.False(t, m.IsSecret("url"))
}
