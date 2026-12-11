package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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
// message=空))，timestamp 秒级且与网关时间差不超过 1 小时；安全机制为「关联应用」时
// 配置 app_token（追加到 URL query，与 hook_token 并列）。关键词/IP 白名单由机器人在
// 蓝信侧配置，无需本插件处理。
// 消息类型支持 text 与完整 JSON 透传（document/linkCard/appCard/oacard/appArticles/
// formatText/system/approveCard 等，凡顶层含 msgType 即透传）。
// 返回协议：{errCode:0,errMsg:"ok",data:{msgId}}；errCode!=0 是业务拒绝（HTTP 200），
// 转成 400+error 让投递链路按「上游业务拒绝、不重试」终结。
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
			{Key: "app_token", Label: "App Token", Type: "password", Help: "安全机制选择「关联应用」时必填（追加到 URL）"},
			{Key: "msg_type", Label: "Message Type", Type: "select", Options: []string{"text"}, Default: "text"},
		},
		SecretFields: []string{"webhook_url", "secret", "app_token"},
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
	endpoint, err := lanxinEndpoint(webhook, req.Config)
	if err != nil {
		return bot.SendResponse{}, err
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     endpoint,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		// 网关级错误：状态码原样交给投递链路分类（429/5xx 可重试，4xx 终结）
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}
	var biz struct {
		ErrCode int    `json:"errCode"`
		ErrMsg  string `json:"errMsg"`
	}
	_ = json.Unmarshal(resp.Body, &biz)
	if biz.ErrCode != 0 {
		// 业务拒绝（HTTP 200 + errCode!=0）：转 400 让投递链路按上游业务拒绝终结，
		// 不消耗重试预算；真实 errCode/errMsg 在 error 与 attempt body 里可见。
		return bot.SendResponse{StatusCode: 400, Body: string(resp.Body)},
			fmt.Errorf("lanxin errCode=%d %s", biz.ErrCode, strings.TrimSpace(biz.ErrMsg))
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

// lanxinEndpoint 官方地址形如
// https://apigw.../v1/bot/hook/messages/create?hook_token=xxx（可选 &app_token=xxx，
// 安全机制为「关联应用」时必填）；webhook_url 由用户整段粘贴，app_token 按需追加。
func lanxinEndpoint(webhook string, cfg map[string]any) (string, error) {
	appToken, _ := cfg["app_token"].(string)
	if strings.TrimSpace(appToken) == "" {
		return webhook, nil
	}
	u, err := url.Parse(webhook)
	if err != nil {
		return "", fmt.Errorf("invalid webhook_url: %w", err)
	}
	q := u.Query()
	if q.Get("app_token") == "" {
		q.Set("app_token", appToken)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func init() { bot.Serve(lanxin{}) }

func main() {}
