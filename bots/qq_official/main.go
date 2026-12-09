package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync/atomic"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

var msgSeq atomic.Int64

type qqOfficial struct{}

func (qqOfficial) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "qq_official",
		DisplayName: "QQ 官方机器人", Version: "1.0.0", Description: "QQ bot openapi（channel/group/c2c）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "app_id", Label: "App ID", Type: "string", Required: true},
			{Key: "app_secret", Label: "App Secret", Type: "password", Required: true},
			{Key: "target_type", Label: "Target Type", Type: "select", Options: []string{"channel", "group", "c2c"}, Default: "channel"},
			{Key: "target_id", Label: "Target ID", Type: "string", Required: true},
			{Key: "msg_id", Label: "Msg ID（被动回复）", Type: "string"},
		},
	}
}

func (qqOfficial) Validate(cfg map[string]any) error {
	for _, k := range []string{"app_id", "app_secret", "target_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	if tt, _ := cfg["target_type"].(string); tt != "" && tt != "channel" && tt != "group" && tt != "c2c" {
		return fmt.Errorf("target_type must be channel, group or c2c")
	}
	return nil
}

func (qqOfficial) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	appID, _ := req.Config["app_id"].(string)
	appSecret, _ := req.Config["app_secret"].(string)
	targetType, _ := req.Config["target_type"].(string)
	if targetType == "" {
		targetType = "channel"
	}
	targetID, _ := req.Config["target_id"].(string)
	msgID, _ := req.Config["msg_id"].(string)

	// 1) getAppAccessToken
	tokenReq, _ := json.Marshal(map[string]any{"appId": appID, "clientSecret": appSecret})
	tokenResp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: "https://bots.qq.com/app/getAppAccessToken",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    tokenReq,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(tokenResp.Body, &token); err != nil || token.AccessToken == "" {
		return bot.SendResponse{StatusCode: tokenResp.Status, Body: string(tokenResp.Body)}, nil
	}

	// 2) send
	endpoint := "https://api.sgroup.qq.com"
	payload := map[string]any{"content": req.Message.Content, "msg_type": 0}
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "QQBot " + token.AccessToken,
	}
	switch targetType {
	case "channel":
		endpoint += "/channels/" + url.PathEscape(targetID) + "/messages"
		headers["X-Union-Appid"] = appID
	case "group":
		endpoint += "/v2/groups/" + url.PathEscape(targetID) + "/messages"
		payload["msg_seq"] = int(msgSeq.Add(1))
	case "c2c":
		endpoint += "/v2/users/" + url.PathEscape(targetID) + "/messages"
		payload["msg_seq"] = int(msgSeq.Add(1))
	default:
		return bot.SendResponse{}, fmt.Errorf("target_type must be channel, group or c2c")
	}
	if msgID != "" {
		payload["msg_id"] = msgID
	}
	body, _ := json.Marshal(payload)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: endpoint, Headers: headers, Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(qqOfficial{}) }

func main() {}
