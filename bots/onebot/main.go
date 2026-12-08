package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type onebot struct{}

func (onebot) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "onebot",
		DisplayName: "OneBot v11（QQ）", Version: "1.0.0", Description: "OneBot v11 HTTP API",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "api_base", Label: "API Base", Type: "string", Required: true},
			{Key: "access_token", Label: "Access Token", Type: "password"},
			{Key: "target_type", Label: "Target Type", Type: "select", Options: []string{"group", "private"}, Default: "group"},
			{Key: "target_id", Label: "Target ID", Type: "string", Required: true},
		},
		SecretFields: []string{"access_token"},
	}
}

func (onebot) Validate(cfg map[string]any) error {
	if s, _ := cfg["api_base"].(string); s == "" {
		return fmt.Errorf("api_base is required")
	}
	if s, _ := cfg["target_id"].(string); s == "" {
		return fmt.Errorf("target_id is required")
	}
	if t, _ := cfg["target_type"].(string); t != "" && t != "group" && t != "private" {
		return fmt.Errorf("target_type must be group or private")
	}
	return nil
}

func (onebot) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	base, _ := req.Config["api_base"].(string)
	base = strings.TrimRight(base, "/")
	targetType, _ := req.Config["target_type"].(string)
	if targetType == "" {
		targetType = "group"
	}
	targetID, _ := req.Config["target_id"].(string)
	var target any = targetID
	if n, err := strconv.ParseInt(targetID, 10, 64); err == nil {
		target = n
	}
	payload := map[string]any{"message": req.Message.Content}
	path := "/send_private_msg"
	if targetType == "group" {
		path = "/send_group_msg"
		payload["group_id"] = target
	} else {
		payload["user_id"] = target
	}
	body, _ := json.Marshal(payload)
	headers := map[string]string{"Content-Type": "application/json"}
	if token, _ := req.Config["access_token"].(string); token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: base + path, Headers: headers, Body: body,
		AllowLoopback: true,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(onebot{}) }

func main() {}
