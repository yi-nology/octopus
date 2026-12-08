package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type echo struct{}

func (echo) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "echobot", DisplayName: "Echo",
		Version: "1.0.0", Description: "test plugin",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "url", Type: "string", Required: true},
			{Key: "sleep_ms", Type: "number"},
			{Key: "spin", Type: "number"},
		},
	}
}

func (echo) Validate(cfg map[string]any) error {
	if s, _ := cfg["url"].(string); s == "" {
		return fmt.Errorf("url is required")
	}
	return nil
}

func (echo) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	url, _ := req.Config["url"].(string)
	if sleep, ok := req.Config["sleep_ms"].(float64); ok && sleep > 0 {
		time.Sleep(time.Duration(sleep) * time.Millisecond)
	}
	if spin, ok := req.Config["spin"].(float64); ok && spin > 0 {
		for i := 0; i < int(spin); i++ {
			_ = i
		}
	}
	body, _ := json.Marshal(map[string]any{"content": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: url, Body: body,
		Headers:       map[string]string{"Content-Type": "application/json"},
		AllowLoopback: true,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(echo{}) }

func main() {}
