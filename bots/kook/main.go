package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type kook struct{}

func (kook) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "kook",
		DisplayName: "KOOK", Version: "1.0.0", Description: "KOOK bot message/create",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "token", Label: "Bot Token", Type: "password", Required: true},
			{Key: "target_type", Label: "Target Type", Type: "select", Options: []string{"group", "person"}, Default: "group"},
			{Key: "channel_id", Label: "Channel ID", Type: "string", Required: true},
			{Key: "msg_type", Label: "消息类型", Type: "select", Options: []string{"text", "kmarkdown"}, Default: "text"},
		},
	}
}

func (kook) Validate(cfg map[string]any) error {
	if t, _ := cfg["token"].(string); t == "" {
		return fmt.Errorf("token is required")
	}
	if c, _ := cfg["channel_id"].(string); c == "" {
		return fmt.Errorf("channel_id is required")
	}
	if tt, _ := cfg["target_type"].(string); tt != "" && tt != "group" && tt != "person" {
		return fmt.Errorf("target_type must be group or person")
	}
	return nil
}

func (kook) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["token"].(string)
	targetType, _ := req.Config["target_type"].(string)
	if targetType == "" {
		targetType = "group"
	}
	msgType := 1 // text
	if mt, _ := req.Config["msg_type"].(string); mt == "kmarkdown" || mt == "markdown" {
		msgType = 9
	}
	channelID, _ := req.Config["channel_id"].(string)

	endpoint := "https://www.kookapp.cn/api/v3/message/create"
	if targetType == "person" || targetType == "private" {
		endpoint = "https://www.kookapp.cn/api/v3/direct-message/create"
	}
	body, _ := json.Marshal(map[string]any{
		"target_id": channelID, "content": req.Message.Content, "type": msgType,
	})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: endpoint,
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bot " + token,
		},
		Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	var biz struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(resp.Body, &biz)
	if resp.Status < 200 || resp.Status >= 300 || biz.Code != 0 {
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(kook{}) }

func main() {}
