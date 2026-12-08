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

type Manifest = core.Manifest
type ConfigField = core.ConfigField
type Capabilities = core.Capabilities
type SendRequest = core.SendRequest
type SendResponse = core.SendResponse
type Message = core.Message
type PluginError = core.PluginError

const APIV1 = core.APIV1

var active Bot

// Serve binds the plugin implementation. Call it from init() so it runs during
// the WASI reactor's _initialize.
func Serve(b Bot) { active = b }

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
