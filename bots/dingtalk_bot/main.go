package main

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

type dingtalk struct{}

func (dingtalk) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "dingtalk_bot",
		DisplayName: "钉钉群机器人", Version: "1.0.0", Description: "钉钉 robot/send（支持加签）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "access_token", Label: "Access Token", Type: "password", Required: true},
			{Key: "sign_secret", Label: "加签 Secret", Type: "password"},
			{Key: "msg_type", Label: "消息类型", Type: "select", Options: []string{"text", "markdown"}, Default: "text"},
		},
	}
}

func (dingtalk) Validate(cfg map[string]any) error {
	if t, _ := cfg["access_token"].(string); t == "" {
		return fmt.Errorf("access_token is required")
	}
	if mt, _ := cfg["msg_type"].(string); mt != "" && mt != "text" && mt != "markdown" {
		return fmt.Errorf("msg_type must be text or markdown")
	}
	return nil
}

// dingtalkSign 加签：HMAC-SHA256(key=secret, data=timestamp+"\n"+secret) → base64。
func dingtalkSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

var dingtalkAPIBase = "https://oapi.dingtalk.com"

func (dingtalk) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["access_token"].(string)
	u := dingtalkAPIBase + "/robot/send?access_token=" + url.QueryEscape(token)
	if secret, _ := req.Config["sign_secret"].(string); secret != "" {
		timestamp := strconv.FormatInt(bot.Now().UnixMilli(), 10)
		sign := dingtalkSign(timestamp, secret)
		u += "&timestamp=" + url.QueryEscape(timestamp) + "&sign=" + url.QueryEscape(sign)
	}
	// 媒体附件：钉钉图片消息必须 base64+md5（md5 为原始字节）
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return bot.SendResponse{}, fmt.Errorf("invalid media_base64: %w", err)
		}
		sum := md5.Sum(raw)
		mediaBody, _ := json.Marshal(map[string]any{
			"msgtype": "image",
			"image":   map[string]string{"base64": b64, "md5": hex.EncodeToString(sum[:])},
		})
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost, URL: u,
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    mediaBody,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	msgType, _ := req.Config["msg_type"].(string)
	if msgType == "" {
		msgType = "text"
	}
	var contentField string
	if msgType == "markdown" {
		contentField = "text"
	} else {
		contentField = "content"
	}
	// markdown：content 字段为 title\nbody 形态太复杂，统一 {"content": 正文}
	body, _ := json.Marshal(map[string]any{
		"msgtype": msgType,
		msgType:   map[string]any{contentField: req.Message.Content},
	})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: u,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: body,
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
		// 业务拒绝（HTTP 200 + errcode!=0）：转 400 终结，不消耗重试预算
		return bot.SendResponse{StatusCode: 400, Body: string(resp.Body)},
			fmt.Errorf("dingtalk errcode=%d %s", biz.ErrCode, strings.TrimSpace(biz.ErrMsg))
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(dingtalk{}) }

func main() {}
