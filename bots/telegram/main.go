package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

var telegramAPIBase = "https://api.telegram.org"

type telegram struct{}

func (telegram) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "telegram",
		DisplayName: "Telegram Bot", Version: "1.0.0", Description: "Telegram sendMessage",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "bot_token", Label: "Bot Token", Type: "password", Required: true},
			{Key: "chat_id", Label: "Chat ID", Type: "string", Required: true},
		},
		SecretFields: []string{"bot_token"},
	}
}

func (telegram) Validate(cfg map[string]any) error {
	if s, _ := cfg["bot_token"].(string); s == "" {
		return fmt.Errorf("bot_token is required")
	}
	if s, _ := cfg["chat_id"].(string); s == "" {
		return fmt.Errorf("chat_id is required")
	}
	return nil
}

func (telegram) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["bot_token"].(string)
	chatID, _ := req.Config["chat_id"].(string)
	body, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     telegramAPIBase + "/bot" + token + "/sendMessage",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(telegram{}) }

func main() {}
