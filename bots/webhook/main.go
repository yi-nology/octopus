package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type webhook struct{}

func (webhook) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "webhook",
		DisplayName: "Webhook", Version: "1.0.0", Description: "Generic JSON webhook",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "url", Label: "URL", Type: "string", Required: true},
			{Key: "headers", Label: "Headers", Type: "json"},
			{Key: "secret", Label: "Secret", Type: "password"},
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
	body, _ := json.Marshal(map[string]any{"content": req.Message.Content, "format": req.Message.Format})
	if secret, _ := req.Config["secret"].(string); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		headers["X-Octopus-Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: url, Headers: headers, Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(webhook{}) }

func main() {}
