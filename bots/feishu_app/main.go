package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

// feishuAPIBase 便于测试覆盖（生产默认飞书开放平台）。
var feishuAPIBase = "https://open.feishu.cn"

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

type feishuApp struct{ cache tokenCache }

func (f *feishuApp) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "feishu_app",
		DisplayName: "飞书应用消息", Version: "1.0.0", Description: "飞书应用消息（im/v1/messages，支持 interactive 卡片透传）",
		Capabilities: bot.Capabilities{Send: true, Card: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "app_id", Label: "App ID", Type: "string", Required: true},
			{Key: "app_secret", Label: "App Secret", Type: "password", Required: true},
			{Key: "receive_id", Label: "Receive ID", Type: "string", Required: true},
			{Key: "receive_id_type", Label: "Receive ID 类型", Type: "select", Options: []string{"chat_id", "open_id", "user_id", "union_id"}, Default: "chat_id"},
			{Key: "msg_type", Label: "消息类型", Type: "select", Options: []string{"text", "interactive"}, Default: "text"},
		},
	}
}

func (f *feishuApp) Validate(cfg map[string]any) error {
	for _, k := range []string{"app_id", "app_secret", "receive_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	if rt, _ := cfg["receive_id_type"].(string); rt != "" && rt != "chat_id" && rt != "open_id" && rt != "user_id" && rt != "union_id" {
		return fmt.Errorf("receive_id_type must be chat_id/open_id/user_id/union_id")
	}
	return nil
}

func (f *feishuApp) getToken(ctx context.Context, cfg map[string]any) (string, error) {
	if t := f.cache.get(); t != "" {
		return t, nil
	}
	appID, _ := cfg["app_id"].(string)
	secret, _ := cfg["app_secret"].(string)
	body, _ := json.Marshal(map[string]any{"app_id": appID, "app_secret": secret})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     feishuAPIBase + "/open-apis/auth/v3/tenant_access_token/internal",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return "", err
	}
	var parsed struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int64  `json:"expire"`
	}
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return "", fmt.Errorf("parse tenant_access_token response: %w", err)
	}
	if parsed.Code != 0 || parsed.TenantAccessToken == "" {
		return "", fmt.Errorf("get tenant_access_token error: %d %s", parsed.Code, parsed.Msg)
	}
	ttl := time.Duration(parsed.Expire) * time.Second
	if ttl <= 0 {
		ttl = 7200 * time.Second
	}
	f.cache.set(parsed.TenantAccessToken, ttl)
	return parsed.TenantAccessToken, nil
}

func isFeishuCardJSON(content string) bool {
	var m map[string]any
	if err := json.Unmarshal([]byte(content), &m); err != nil {
		return false
	}
	if t, ok := m["type"].(string); ok && t == "interactive" {
		return true
	}
	_, ok := m["elements"]
	return ok
}

func (f *feishuApp) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, err := f.getToken(ctx, req.Config)
	if err != nil {
		return bot.SendResponse{}, err
	}
	receiveID, _ := req.Config["receive_id"].(string)
	receiveIDType, _ := req.Config["receive_id_type"].(string)
	if receiveIDType == "" {
		receiveIDType = "chat_id"
	}
	msgType, _ := req.Config["msg_type"].(string)
	if msgType == "" {
		msgType = "text"
	}
	content := req.Message.Content
	// interactive 卡片 JSON 透传；text 包装为 content JSON string（与飞书 API 语义一致）
	if msgType == "text" && isFeishuCardJSON(content) {
		msgType = "interactive"
	}
	msgContent := content
	if msgType == "text" {
		encoded, _ := json.Marshal(content)
		msgContent = fmt.Sprintf(`{"text":%s}`, encoded)
	}
	// 媒体附件：飞书图片 = 素材上传取 image_key → img 消息（content 为 JSON 字符串）
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return bot.SendResponse{}, fmt.Errorf("invalid media_base64: %w", err)
		}
		filename, _ := req.Message.Metadata["media_name"].(string)
		key, err := f.uploadImage(ctx, token, filename, raw)
		if err != nil {
			return bot.SendResponse{}, err
		}
		imgContent, _ := json.Marshal(map[string]string{"image_key": key})
		imgBody, _ := json.Marshal(map[string]any{
			"receive_id": receiveID, "msg_type": "image", "content": string(imgContent),
		})
		imgResp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost,
			URL:    feishuAPIBase + "/open-apis/im/v1/messages?receive_id_type=" + receiveIDType,
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bearer " + token,
			},
			Body: imgBody,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		var imgBiz struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(imgResp.Body, &imgBiz)
		if imgResp.Status < 200 || imgResp.Status >= 300 || imgBiz.Code != 0 {
			return bot.SendResponse{StatusCode: imgResp.Status, Body: string(imgResp.Body)}, nil
		}
		return bot.SendResponse{StatusCode: imgResp.Status, Body: string(imgResp.Body)}, nil
	}

	body, _ := json.Marshal(map[string]any{
		"receive_id": receiveID,
		"msg_type":   msgType,
		"content":    msgContent,
	})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost,
		URL:    feishuAPIBase + "/open-apis/im/v1/messages?receive_id_type=" + receiveIDType,
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + token,
		},
		Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	var biz struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(resp.Body, &biz)
	if resp.Status < 200 || resp.Status >= 300 || biz.Code != 0 {
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

// buildMultipart 手工拼 multipart/form-data（飞书素材上传需要 file part）。
func buildMultipart(fields map[string]string, fileField, filename string, data []byte) ([]byte, string) {
	boundary := "octopus" + strconv.FormatInt(time.Now().UnixNano(), 16)
	var b strings.Builder
	for k, v := range fields {
		fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=%q\r\n\r\n%s\r\n", boundary, k, v)
	}
	fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=%q; filename=%q\r\nContent-Type: application/octet-stream\r\n\r\n", boundary, fileField, filename)
	b.Write(data)
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return []byte(b.String()), "multipart/form-data; boundary=" + boundary
}

// uploadImage 上传素材图片，返回 image_key（im/v1/images?type=message）。
func (f *feishuApp) uploadImage(ctx context.Context, token, filename string, raw []byte) (string, error) {
	if filename == "" {
		filename = "image"
	}
	body, ctype := buildMultipart(map[string]string{
		"file_name":  filename,
		"file_type":  "stream",
		"image_type": "message",
	}, "file", filename, raw)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     feishuAPIBase + "/open-apis/im/v1/images?type=message",
		Headers: map[string]string{"Authorization": "Bearer " + token, "Content-Type": ctype},
		Body:    body,
	})
	if err != nil {
		return "", err
	}
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			ImageKey string `json:"image_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return "", fmt.Errorf("parse image upload response: %w", err)
	}
	if resp.Status < 200 || resp.Status >= 300 || parsed.Code != 0 || parsed.Data.ImageKey == "" {
		return "", fmt.Errorf("upload image error: status=%d code=%d %s", resp.Status, parsed.Code, parsed.Msg)
	}
	return parsed.Data.ImageKey, nil
}

func init() { bot.Serve(&feishuApp{}) }

func main() {}
