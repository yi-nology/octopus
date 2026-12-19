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

// tokenCache 实例内 access_token 缓存（提前 300s 失效）。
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

var wechatMPAPIBase = "https://api.weixin.qq.com"

type wechatMP struct {
	cache tokenCache
}

func (w *wechatMP) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "wechat_mp",
		DisplayName: "微信公众号", Version: "1.0.0", Description: "公众号模板消息（template/send）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "app_id", Label: "App ID", Type: "string", Required: true},
			{Key: "app_secret", Label: "App Secret", Type: "password", Required: true},
			{Key: "template_id", Label: "模板 ID", Type: "string", Required: true},
			{Key: "to_user", Label: "接收人 OpenID", Type: "string", Required: true},
			{Key: "url", Label: "跳转链接", Type: "string"},
		},
	}
}

func (w *wechatMP) Validate(cfg map[string]any) error {
	for _, k := range []string{"app_id", "app_secret", "template_id", "to_user"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	return nil
}

func (w *wechatMP) getToken(ctx context.Context, cfg map[string]any) (string, error) {
	if t := w.cache.get(); t != "" {
		return t, nil
	}
	appID, _ := cfg["app_id"].(string)
	secret, _ := cfg["app_secret"].(string)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodGet,
		URL:    fmt.Sprintf("%s/cgi-bin/token?grant_type=client_credential&appid=%s&secret=%s", wechatMPAPIBase, appID, secret),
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

func (w *wechatMP) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, err := w.getToken(ctx, req.Config)
	if err != nil {
		return bot.SendResponse{}, err
	}
	templateID, _ := req.Config["template_id"].(string)
	toUser, _ := req.Config["to_user"].(string)
	payload := map[string]any{
		"touser":      toUser,
		"template_id": templateID,
		"data": map[string]any{
			"content": map[string]any{"value": req.Message.Content},
		},
	}
	if u, _ := req.Config["url"].(string); u != "" {
		payload["url"] = u
	}
	body, _ := json.Marshal(payload)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     fmt.Sprintf("%s/cgi-bin/message/template/send?access_token=%s", wechatMPAPIBase, token),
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
		// 业务拒绝（HTTP 200 + errcode!=0）：转 400 终结（同 dingtalk_bot/dingtalk_work/wechat_app）
		return bot.SendResponse{StatusCode: 400, Body: string(resp.Body)},
			fmt.Errorf("wechat mp errcode=%d %s", biz.ErrCode, strings.TrimSpace(biz.ErrMsg))
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(&wechatMP{}) }

func main() {}
