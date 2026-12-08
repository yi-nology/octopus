package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type feishu struct{}

func (feishu) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "feishu_bot",
		DisplayName: "飞书群机器人", Version: "1.0.0", Description: "Feishu bot webhook",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "string", Required: true},
			{Key: "sign_secret", Label: "Sign Secret", Type: "password"},
		},
		SecretFields: []string{"sign_secret"},
	}
}

func (feishu) Validate(cfg map[string]any) error {
	if s, _ := cfg["webhook_url"].(string); s == "" {
		return fmt.Errorf("webhook_url is required")
	}
	return nil
}

func (feishu) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	url, _ := req.Config["webhook_url"].(string)
	body := map[string]any{
		"msg_type": "text",
		"content":  map[string]any{"text": req.Message.Content},
	}
	if secret, _ := req.Config["sign_secret"].(string); secret != "" {
		ts := strconv.FormatInt(bot.Now().Unix(), 10)
		body["timestamp"] = ts
		body["sign"] = feishuSign(ts, secret)
	}
	raw, _ := json.Marshal(body)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: url,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: raw,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func feishuSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func init() { bot.Serve(feishu{}) }

func main() {}
