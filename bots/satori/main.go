package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type satori struct{}

func (satori) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "satori",
		DisplayName: "Satori", Version: "1.0.0", Description: "Satori protocol message.create",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "api_base", Label: "API Base", Type: "string", Required: true},
			{Key: "token", Label: "Token", Type: "password", Required: true},
			{Key: "channel_id", Label: "Channel ID", Type: "string", Required: true},
		},
	}
}

func (satori) Validate(cfg map[string]any) error {
	for _, k := range []string{"api_base", "token", "channel_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	return nil
}

func (satori) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	base, _ := req.Config["api_base"].(string)
	token, _ := req.Config["token"].(string)
	channelID, _ := req.Config["channel_id"].(string)
	endpoint := strings.TrimRight(base, "/") + "/message.create"
	body, _ := json.Marshal(map[string]any{
		"channel_id": channelID, "content": req.Message.Content,
	})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: endpoint,
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + token,
		},
		Body:          body,
		AllowLoopback: true,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(satori{}) }

func main() {}
