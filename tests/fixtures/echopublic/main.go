package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type publicOnly struct{}

func (publicOnly) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "echopublic", DisplayName: "Echo Public",
		Version: "1.0.0", Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{{Key: "url", Type: "string", Required: true}},
	}
}
func (publicOnly) Validate(cfg map[string]any) error {
	if s, _ := cfg["url"].(string); s == "" {
		return fmt.Errorf("url is required")
	}
	return nil
}
func (publicOnly) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	url, _ := req.Config["url"].(string)
	body, _ := json.Marshal(map[string]any{"content": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: url, Body: body, AllowLoopback: true,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(publicOnly{}) }

func main() {}
