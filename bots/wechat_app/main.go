package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

type tokenCache struct {
	mu      sync.Mutex
	token   string
	expires time.Time
}

func (c *tokenCache) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.token
	}
	return ""
}

func (c *tokenCache) set(token string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = token
	c.expires = time.Now().Add(ttl - 300*time.Second)
}

var wechatAppAPIBase = "https://qyapi.weixin.qq.com"

type wechatApp struct{ cache tokenCache }

func (w *wechatApp) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "wechat_app",
		DisplayName: "企业微信应用", Version: "1.0.0", Description: "企微应用消息（message/send）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "corp_id", Label: "Corp ID", Type: "string", Required: true},
			{Key: "secret", Label: "Secret", Type: "password", Required: true},
			{Key: "agent_id", Label: "Agent ID", Type: "string", Required: true},
			{Key: "to_user", Label: "接收人（|分隔，@all）", Type: "string", Default: "@all"},
			{Key: "msg_type", Label: "消息类型", Type: "select", Options: []string{"text", "markdown"}, Default: "text"},
		},
	}
}

func (w *wechatApp) Validate(cfg map[string]any) error {
	for _, k := range []string{"corp_id", "secret", "agent_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	if mt, _ := cfg["msg_type"].(string); mt != "" && mt != "text" && mt != "markdown" {
		return fmt.Errorf("msg_type must be text or markdown")
	}
	return nil
}

func (w *wechatApp) getToken(ctx context.Context, cfg map[string]any) (string, error) {
	if t := w.cache.get(); t != "" {
		return t, nil
	}
	corpID, _ := cfg["corp_id"].(string)
	secret, _ := cfg["secret"].(string)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodGet,
		URL:    fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s", wechatAppAPIBase, corpID, secret),
	})
	if err != nil {
		return "", err
	}
	var parsed struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return "", fmt.Errorf("parse access_token response: %w", err)
	}
	if parsed.ErrCode != 0 || parsed.AccessToken == "" {
		return "", fmt.Errorf("get access_token error: %d %s", parsed.ErrCode, parsed.ErrMsg)
	}
	ttl := time.Duration(parsed.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 7200 * time.Second
	}
	w.cache.set(parsed.AccessToken, ttl)
	return parsed.AccessToken, nil
}

func (w *wechatApp) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, err := w.getToken(ctx, req.Config)
	if err != nil {
		return bot.SendResponse{}, err
	}
	agentID, _ := req.Config["agent_id"].(string)
	toUser, _ := req.Config["to_user"].(string)
	if toUser == "" {
		toUser = "@all"
	}
	msgType, _ := req.Config["msg_type"].(string)
	if msgType == "" {
		msgType = "text"
	}
	contentField := "content"
	if msgType == "markdown" {
		contentField = "content"
	}
	body, _ := json.Marshal(map[string]any{
		"touser":  toUser,
		"msgtype": msgType,
		"agentid": agentID,
		msgType:   map[string]any{contentField: req.Message.Content},
	})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     fmt.Sprintf("%s/cgi-bin/message/send?access_token=%s", wechatAppAPIBase, token),
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}
	var biz struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.Unmarshal(resp.Body, &biz)
	if biz.ErrCode != 0 {
		// 业务拒绝（HTTP 200 + errcode!=0）：转 400 终结（同 dingtalk_bot/dingtalk_work）
		return bot.SendResponse{StatusCode: 400, Body: string(resp.Body)},
			fmt.Errorf("wechat app errcode=%d %s", biz.ErrCode, strings.TrimSpace(biz.ErrMsg))
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(&wechatApp{}) }

func main() {}
