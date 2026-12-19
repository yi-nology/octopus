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

var dingtalkWorkAPIBase = "https://oapi.dingtalk.com"

type dingtalkWork struct{ cache tokenCache }

func (d *dingtalkWork) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "dingtalk_work",
		DisplayName: "钉钉工作通知", Version: "1.0.0", Description: "钉钉工作通知（asyncsend_v2）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "app_key", Label: "App Key", Type: "string", Required: true},
			{Key: "app_secret_dt", Label: "App Secret", Type: "password", Required: true},
			{Key: "agent_id_dt", Label: "Agent ID", Type: "string", Required: true},
			{Key: "dept_id", Label: "部门 ID（留空发全员）", Type: "string"},
			{Key: "msg_type", Label: "消息类型", Type: "select", Options: []string{"text", "markdown"}, Default: "text"},
		},
	}
}

func (d *dingtalkWork) Validate(cfg map[string]any) error {
	for _, k := range []string{"app_key", "app_secret_dt", "agent_id_dt"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	return nil
}

func (d *dingtalkWork) getToken(ctx context.Context, cfg map[string]any) (string, error) {
	if t := d.cache.get(); t != "" {
		return t, nil
	}
	appKey, _ := cfg["app_key"].(string)
	secret, _ := cfg["app_secret_dt"].(string)
	body, _ := json.Marshal(map[string]any{"appkey": appKey, "appsecret": secret})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     dingtalkWorkAPIBase + "/gettoken",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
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
	d.cache.set(parsed.AccessToken, ttl)
	return parsed.AccessToken, nil
}

func (d *dingtalkWork) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, err := d.getToken(ctx, req.Config)
	if err != nil {
		return bot.SendResponse{}, err
	}
	agentID, _ := req.Config["agent_id_dt"].(string)
	msgType, _ := req.Config["msg_type"].(string)
	if msgType == "" {
		msgType = "text"
	}
	var msg map[string]any
	if msgType == "markdown" {
		msg = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"title": "消息通知", "text": req.Message.Content},
		}
	} else {
		msg = map[string]any{
			"msgtype": "text",
			"text":    map[string]any{"content": req.Message.Content},
		}
	}
	payload := map[string]any{
		"agent_id":    agentID,
		"userid_list": "@all",
		"msg":         msg,
	}
	if dept, _ := req.Config["dept_id"].(string); dept != "" {
		payload["dept_id_list"] = dept
		delete(payload, "userid_list")
	}
	body, _ := json.Marshal(payload)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     fmt.Sprintf("%s/topapi/message/corpconversation/asyncsend_v2?access_token=%s", dingtalkWorkAPIBase, token),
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
		// 业务拒绝（HTTP 200 + errcode!=0）：转 400 终结，不消耗重试预算（同 dingtalk_bot）
		return bot.SendResponse{StatusCode: 400, Body: string(resp.Body)},
			fmt.Errorf("dingtalk work errcode=%d %s", biz.ErrCode, strings.TrimSpace(biz.ErrMsg))
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(&dingtalkWork{}) }

func main() {}
