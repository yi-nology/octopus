package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

var lineAPIBase = "https://api.line.me"

type line struct{}

func (line) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "line",
		DisplayName: "LINE", Version: "1.0.0", Description: "LINE Messaging API push",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "channel_access_token", Label: "Channel Access Token", Type: "password", Required: true},
			{Key: "target_id", Label: "Target ID", Type: "string", Required: true},
		},
	}
}

func (line) Validate(cfg map[string]any) error {
	if t, _ := cfg["channel_access_token"].(string); t == "" {
		return fmt.Errorf("channel_access_token is required")
	}
	if t, _ := cfg["target_id"].(string); t == "" {
		return fmt.Errorf("target_id is required")
	}
	return nil
}

func (line) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["channel_access_token"].(string)
	targetID, _ := req.Config["target_id"].(string)
	body, _ := json.Marshal(map[string]any{
		"to":       targetID,
		"messages": []map[string]any{{"type": "text", "text": req.Message.Content}},
	})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: lineAPIBase + "/v2/bot/message/push",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + token,
		},
		Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(line{}) }

func main() {}
