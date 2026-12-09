package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type discord struct{}

func (discord) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "discord",
		DisplayName: "Discord", Version: "1.0.0", Description: "Webhook / Bot REST API",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "string"},
			{Key: "bot_token", Label: "Bot Token", Type: "password"},
			{Key: "channel_id", Label: "Channel ID", Type: "string"},
		},
	}
}

func (discord) Validate(cfg map[string]any) error {
	wh, _ := cfg["webhook_url"].(string)
	token, _ := cfg["bot_token"].(string)
	if wh == "" && token == "" {
		return fmt.Errorf("webhook_url or bot_token is required")
	}
	if token != "" {
		if ch, _ := cfg["channel_id"].(string); ch == "" {
			return fmt.Errorf("channel_id is required when using bot_token")
		}
	}
	return nil
}

// payload 内容是完整 Discord payload JSON（含 content/embeds）时直接透传。
func payload(content string) []byte {
	if len(content) > 0 && content[0] == '{' {
		var m map[string]any
		if json.Unmarshal([]byte(content), &m) == nil {
			if _, ok := m["content"]; ok {
				b, _ := json.Marshal(m)
				return b
			}
			if _, ok := m["embeds"]; ok {
				b, _ := json.Marshal(m)
				return b
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"content": content})
	return b
}

func (discord) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["bot_token"].(string)
	body := payload(req.Message.Content)

	if token != "" {
		channelID, _ := req.Config["channel_id"].(string)
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost,
			URL:    "https://discord.com/api/v10/channels/" + channelID + "/messages",
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bot " + token,
			},
			Body: body,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	webhook, _ := req.Config["webhook_url"].(string)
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
	// webhook 204 No Content = 成功
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(discord{}) }

func main() {}
