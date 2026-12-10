package main

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

// wecom_bot 是企业微信群机器人（webhook 出站）。群机器人没有入站回调；
// 智能机器人 AIBot 的 WS 双向能力需要 host socket/WS import，后续批次再接。
type wecomBot struct{}

func (wecomBot) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "wecom_bot",
		DisplayName: "企业微信群机器人", Version: "1.0.0",
		Description:  "企微群机器人 webhook（text/markdown/image/JSON 透传）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "password", Required: true},
			{Key: "msg_type", Label: "Message Type", Type: "select", Options: []string{"markdown", "text", "image"}, Default: "markdown"},
		},
		SecretFields: []string{"webhook_url"},
	}
}

func (wecomBot) Validate(cfg map[string]any) error {
	if v, _ := cfg["webhook_url"].(string); strings.TrimSpace(v) == "" {
		return fmt.Errorf("webhook_url is required")
	}
	return nil
}

// buildWecomPayload 与 v1 语义一致：
//   - 内容已是完整消息 JSON（顶层含 msgtype）→ 直接透传（news/file/template_card 等）
//   - msg_type=image 且内容为原始 base64 → 补 md5 组装 image 载荷
//   - 其余按 {msgtype: mt, mt: {content: ...}} 包装
func buildWecomPayload(msgType, content string) (map[string]any, error) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "{") {
		var m map[string]any
		if err := json.Unmarshal([]byte(trimmed), &m); err == nil {
			if _, ok := m["msgtype"]; ok {
				return m, nil
			}
			if _, ok := m["msg_type"]; ok {
				return m, nil
			}
		}
	}
	if msgType == "" {
		msgType = "markdown"
	}
	if msgType == "image" {
		sum := md5.Sum([]byte(content))
		return map[string]any{
			"msgtype": "image",
			"image": map[string]string{
				"base64": base64.StdEncoding.EncodeToString([]byte(content)),
				"md5":    hex.EncodeToString(sum[:]),
			},
		}, nil
	}
	return map[string]any{
		"msgtype": msgType,
		msgType:   map[string]any{"content": content},
	}, nil
}

func (wecomBot) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	webhook, _ := req.Config["webhook_url"].(string)
	msgType, _ := req.Config["msg_type"].(string)
	if strings.TrimSpace(webhook) == "" {
		return bot.SendResponse{}, fmt.Errorf("webhook_url is required")
	}
	payload, err := buildWecomPayload(msgType, req.Message.Content)
	if err != nil {
		return bot.SendResponse{}, err
	}
	body, _ := json.Marshal(payload)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     webhook,
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(wecomBot{}) }

func main() {}
