package botplugin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type echoBot struct{}

func (echoBot) Manifest() Manifest {
	return Manifest{APIVersion: APIV1, ABIVersion: 1, Name: "echo", Capabilities: Capabilities{Send: true}}
}
func (echoBot) Validate(map[string]any) error { return nil }
func (echoBot) Send(context.Context, SendRequest) (SendResponse, error) {
	return SendResponse{StatusCode: 200}, nil
}

func TestServeNative(t *testing.T) {
	Serve(echoBot{})
	require.Equal(t, 200, HandleSend(SendRequest{}).StatusCode)
	require.Equal(t, true, HandleValidate(map[string]any{})["ok"])
}
