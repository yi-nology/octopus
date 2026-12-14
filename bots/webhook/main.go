package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

type webhook struct{}

func (webhook) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "webhook",
		DisplayName: "Webhook", Version: "1.1.0", Description: "Generic JSON webhook",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "url", Label: "URL", Type: "string", Required: true},
			{Key: "headers", Label: "Headers", Type: "json"},
			{Key: "secret", Label: "Secret", Type: "password"},
			{Key: "allow_loopback", Label: "Allow Loopback", Type: "boolean", Help: "本机/内网自测用；生产保持关闭"},
		},
		SecretFields: []string{"secret"},
	}
}

func (webhook) Validate(cfg map[string]any) error {
	if s, _ := cfg["url"].(string); s == "" {
		return fmt.Errorf("url is required")
	}
	return nil
}

func (webhook) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	url, _ := req.Config["url"].(string)
	headers := map[string]string{"Content-Type": "application/json"}
	if raw, ok := req.Config["headers"]; ok {
		switch v := raw.(type) {
		case map[string]any:
			for k, hv := range v {
				headers[k] = fmt.Sprint(hv)
			}
		case string:
			_ = json.Unmarshal([]byte(v), &headers)
		}
	}
	bodyMap := map[string]any{"content": req.Message.Content, "format": req.Message.Format}
	// 媒体附件透传：通用 webhook 是最开放的出站，附带 media 供集成方自行消费
	// （base64 原样传，5MiB 附件 → ~6.7MiB base64，guest 出站 8MiB 上限内）
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		name, _ := req.Message.Metadata["media_name"].(string)
		ctype, _ := req.Message.Metadata["media_content_type"].(string)
		bodyMap["media"] = map[string]any{
			"filename": name, "content_type": ctype, "base64": b64,
		}
	}
	body, _ := json.Marshal(bodyMap)
	if secret, _ := req.Config["secret"].(string); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		headers["X-Octopus-Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: url, Headers: headers, Body: body,
		AllowLoopback: boolConfig(req.Config, "allow_loopback"),
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(webhook{}) }

func main() {}

func boolConfig(cfg map[string]any, key string) bool {
	v, _ := cfg[key].(bool)
	return v
}
