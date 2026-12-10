package botplugin

import (
	"context"
	"encoding/json"

	core "github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type Bot interface {
	Manifest() core.Manifest
	Validate(config map[string]any) error
	Send(ctx context.Context, req core.SendRequest) (core.SendResponse, error)
}

// Receiver 是可选的双向能力：manifest capabilities.receive=true 时必须实现。
// Receive 做一次有界长轮询，timeout 内无消息返回空切片。
type Receiver interface {
	Receive(ctx context.Context, req core.ReceiveRequest) ([]core.InboundMessage, error)
}

type Manifest = core.Manifest
type ConfigField = core.ConfigField
type Capabilities = core.Capabilities
type SendRequest = core.SendRequest
type SendResponse = core.SendResponse
type Message = core.Message
type PluginError = core.PluginError
type InboundMessage = core.InboundMessage
type ReceiveRequest = core.ReceiveRequest
type ReceiveResponse = core.ReceiveResponse

const APIV1 = core.APIV1

var (
	active         Bot
	activeReceiver Receiver
)

// Serve binds the plugin implementation. Call it from init() so it runs during
// the WASI reactor's _initialize. If b implements Receiver, bot_receive is
// served as well (manifest must set capabilities.receive).
func Serve(b Bot) {
	active = b
	activeReceiver = nil
	if r, ok := b.(Receiver); ok {
		activeReceiver = r
	}
}

func HandleValidate(config map[string]any) (resp map[string]any) {
	defer func() {
		if r := recover(); r != nil {
			resp = map[string]any{"error": map[string]string{"code": "panic", "message": "bot panic"}}
		}
	}()
	if active == nil {
		return map[string]any{"error": map[string]string{"code": "no_bot", "message": "Serve not called"}}
	}
	if err := active.Validate(config); err != nil {
		return map[string]any{"error": map[string]string{"code": "invalid_config", "message": err.Error()}}
	}
	return map[string]any{"ok": true}
}

func HandleSend(req core.SendRequest) (out core.SendResponse) {
	defer func() {
		if r := recover(); r != nil {
			out = core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "panic", Message: "bot panic"}}
		}
	}()
	if active == nil {
		return core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "no_bot", Message: "Serve not called"}}
	}
	resp, err := active.Send(context.Background(), req)
	if err != nil {
		return core.SendResponse{StatusCode: 500, Error: &core.PluginError{Code: "upstream_error", Message: err.Error()}}
	}
	return resp
}

func DecodeConfig(cfg map[string]any, out any) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// HandleReceive 单次有界长轮询。timeout 内无消息返回空 messages。
func HandleReceive(req core.ReceiveRequest) (out core.ReceiveResponse) {
	defer func() {
		if r := recover(); r != nil {
			out = core.ReceiveResponse{Error: &core.PluginError{Code: "panic", Message: "bot panic"}}
		}
	}()
	if activeReceiver == nil {
		return core.ReceiveResponse{Error: &core.PluginError{Code: "no_receiver", Message: "bot does not implement Receiver"}}
	}
	msgs, err := activeReceiver.Receive(context.Background(), req)
	if err != nil {
		return core.ReceiveResponse{Error: &core.PluginError{Code: "receive_error", Message: err.Error()}}
	}
	return core.ReceiveResponse{Messages: msgs}
}
