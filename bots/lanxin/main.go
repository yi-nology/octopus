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
	"strings"
	"time"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

// lanxin 蓝信 webhook 群机器人（出站）。
//
// 协议（developer.lanxin.cn webhook机器人使用说明）：
//
//	POST {webhook_url}   （webhook_url 即创建机器人时下发的完整推送地址，含 hook_token）
//	{"sign":"..","timestamp":"..","msgType":"text","msgData":{"text":{"content":".."}}}
//
// 安全机制为「加签」时配置 secret：sign = base64(HMAC-SHA256(key=timestamp+"@"+secret,
// message=空))，timestamp 秒级且与网关时间差不超过 1 小时。关键词/IP 白名单/关联应用
// 由机器人在蓝信侧配置，无需本插件处理。
// 消息类型支持 text 与完整 JSON 透传（document/linkCard/appCard/oaCard/appArticles）。
// 官方限频：每机器人 20 条/分钟（平台侧按通道限流兜底）。
type lanxin struct{}

func (lanxin) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "lanxin",
		DisplayName: "蓝信机器人", Version: "1.0.0",
		Description:  "蓝信 webhook 群机器人（text + 消息 JSON 透传，支持加签）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "password", Required: true, Help: "群管理页创建 webhook 机器人下发的完整推送地址（含 hook_token）"},
			{Key: "secret", Label: "签名密钥", Type: "password", Help: "安全机制选择「加签」时必填"},
			{Key: "msg_type", Label: "Message Type", Type: "select", Options: []string{"text"}, Default: "text"},
		},
		SecretFields: []string{"webhook_url", "secret"},
	}
}

func (lanxin) Validate(cfg map[string]any) error {
	if v, _ := cfg["webhook_url"].(string); strings.TrimSpace(v) == "" {
		return fmt.Errorf("webhook_url is required")
	}
	return nil
}

// buildLanxinPayload：内容已是完整消息 JSON（顶层含 msgType）→ 透传；否则按 text 包装。
func buildLanxinPayload(msgType, content string) (map[string]any, error) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "{") {
		var m map[string]any
		if err := json.Unmarshal([]byte(trimmed), &m); err == nil {
			if _, ok := m["msgType"]; ok {
				return m, nil
			}
		}
	}
	if msgType == "" {
		msgType = "text"
	}
	return map[string]any{
		"msgType": msgType,
		"msgData": map[string]any{
			msgType: map[string]any{"content": content},
		},
	}, nil
}

// lanxinSign 蓝信加签：stringToSign = timestamp+"@"+secret，HMAC-SHA256 以其为 key、
// 消息体为空，结果 base64（与官方 Go 示例一致）。
func lanxinSign(timestamp int64, secret string) string {
	stringToSign := strconv.FormatInt(timestamp, 10) + "@" + secret
	mac := hmac.New(sha256.New, []byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (lanxin) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	webhook, _ := req.Config["webhook_url"].(string)
	msgType, _ := req.Config["msg_type"].(string)
	if strings.TrimSpace(webhook) == "" {
		return bot.SendResponse{}, fmt.Errorf("webhook_url is required")
	}
	payload, err := buildLanxinPayload(msgType, req.Message.Content)
	if err != nil {
		return bot.SendResponse{}, err
	}
	if secret, _ := req.Config["secret"].(string); secret != "" {
		ts := time.Now().Unix()
		payload["timestamp"] = strconv.FormatInt(ts, 10)
		payload["sign"] = lanxinSign(ts, secret)
	}
	body, _ := json.Marshal(payload)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     webhook,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(lanxin{}) }

func main() {}
