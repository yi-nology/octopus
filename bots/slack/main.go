package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type slack struct{}

func (slack) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "slack",
		DisplayName: "Slack", Version: "1.0.0", Description: "Incoming Webhook / chat.postMessage",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "string"},
			{Key: "bot_token", Label: "Bot Token", Type: "password"},
			{Key: "channel", Label: "Channel", Type: "string"},
		},
	}
}

func (slack) Validate(cfg map[string]any) error {
	wh, _ := cfg["webhook_url"].(string)
	token, _ := cfg["bot_token"].(string)
	if wh == "" && token == "" {
		return fmt.Errorf("webhook_url or bot_token is required")
	}
	if token != "" {
		if ch, _ := cfg["channel"].(string); ch == "" {
			return fmt.Errorf("channel is required when using bot_token")
		}
	}
	return nil
}

func (slack) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	webhook, _ := req.Config["webhook_url"].(string)
	token, _ := req.Config["bot_token"].(string)
	channel, _ := req.Config["channel"].(string)

	body, _ := json.Marshal(map[string]any{"text": req.Message.Content})
	if token != "" {
		body, _ = json.Marshal(map[string]any{
			"channel": channel, "text": req.Message.Content,
		})
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost, URL: "https://slack.com/api/chat.postMessage",
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bearer " + token,
			},
			Body: body,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		// Slack API 业务错误 HTTP 200 但 {"ok":false}
		var biz struct {
			OK bool `json:"ok"`
		}
		_ = json.Unmarshal(resp.Body, &biz)
		if resp.Status < 200 || resp.Status >= 300 || !biz.OK {
			return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	if webhook == "" {
		return bot.SendResponse{}, fmt.Errorf("webhook_url is required")
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: webhook,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(slack{}) }

func main() {}
