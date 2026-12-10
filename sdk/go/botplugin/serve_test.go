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
	require.NotNil(t, HandleReceive(ReceiveRequest{}).Error)
}

type recvBot struct{ echoBot }

func (recvBot) Receive(context.Context, ReceiveRequest) ([]InboundMessage, error) {
	return []InboundMessage{{ChatID: "c1", Content: "hi"}}, nil
}

func TestHandleReceiveNative(t *testing.T) {
	Serve(recvBot{})
	resp := HandleReceive(ReceiveRequest{TimeoutMS: 100})
	require.Nil(t, resp.Error)
	require.Len(t, resp.Messages, 1)
	require.Equal(t, "hi", resp.Messages[0].Content)

	// 重新 Serve 一个非 Receiver bot 必须清掉旧 receiver
	Serve(echoBot{})
	require.Equal(t, "no_receiver", HandleReceive(ReceiveRequest{}).Error.Code)
}
