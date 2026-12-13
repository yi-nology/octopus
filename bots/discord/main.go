package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

var discordAPIBase = "https://discord.com/api/v10"

type discord struct{}

func (discord) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "discord",
		DisplayName: "Discord", Version: "1.0.0", Description: "Webhook / Bot REST API",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "string"},
			{Key: "bot_token", Label: "Bot Token", Type: "password"},
			{Key: "channel_id", Label: "Channel ID", Type: "string"},
		},
	}
}

func (discord) Validate(cfg map[string]any) error {
	wh, _ := cfg["webhook_url"].(string)
	token, _ := cfg["bot_token"].(string)
	if wh == "" && token == "" {
		return fmt.Errorf("webhook_url or bot_token is required")
	}
	if token != "" {
		if ch, _ := cfg["channel_id"].(string); ch == "" {
			return fmt.Errorf("channel_id is required when using bot_token")
		}
	}
	return nil
}

// payload 内容是完整 Discord payload JSON（含 content/embeds）时直接透传。
func payload(content string) []byte {
	if len(content) > 0 && content[0] == '{' {
		var m map[string]any
		if json.Unmarshal([]byte(content), &m) == nil {
			if _, ok := m["content"]; ok {
				b, _ := json.Marshal(m)
				return b
			}
			if _, ok := m["embeds"]; ok {
				b, _ := json.Marshal(m)
				return b
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"content": content})
	return b
}

// buildMultipart 手工拼 multipart/form-data（Discord 附件上传需要 payload_json + files[0]）。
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

// sendMedia 附件上传：payload_json（content + attachments 声明）+ files[0] 文件 part，
// webhook 与 bot token 两种投递口同构（Discord 统一 multipart 端点）。
func (discord) sendMedia(ctx context.Context, req bot.SendRequest, raw []byte, filename string) (bot.SendResponse, error) {
	if filename == "" {
		filename = "file"
	}
	var p map[string]any
	if err := json.Unmarshal(payload(req.Message.Content), &p); err != nil {
		p = map[string]any{"content": req.Message.Content}
	}
	p["attachments"] = []map[string]any{{"id": 0, "filename": filename}}
	pj, _ := json.Marshal(p)
	body, ctype := buildMultipart(map[string]string{"payload_json": string(pj)}, "files[0]", filename, raw)

	token, _ := req.Config["bot_token"].(string)
	if token != "" {
		channelID, _ := req.Config["channel_id"].(string)
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost,
			URL:    discordAPIBase + "/channels/" + channelID + "/messages",
			Headers: map[string]string{
				"Content-Type":  ctype,
				"Authorization": "Bot " + token,
			},
			Body: body,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}
	webhook, _ := req.Config["webhook_url"].(string)
	if webhook == "" {
		return bot.SendResponse{}, fmt.Errorf("webhook_url is required")
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: webhook,
		Headers: map[string]string{"Content-Type": ctype}, Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func (discord) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["bot_token"].(string)
	body := payload(req.Message.Content)

	// 媒体附件：multipart 上传（attachments 声明 + files[0]）
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return bot.SendResponse{}, fmt.Errorf("invalid media_base64: %w", err)
		}
		filename, _ := req.Message.Metadata["media_name"].(string)
		return discord{}.sendMedia(ctx, req, raw, filename)
	}

	if token != "" {
		channelID, _ := req.Config["channel_id"].(string)
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost,
			URL:    "https://discord.com/api/v10/channels/" + channelID + "/messages",
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bot " + token,
			},
			Body: body,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	webhook, _ := req.Config["webhook_url"].(string)
	if webhook == "" {
		return bot.SendResponse{}, fmt.Errorf("webhook_url is required")
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: webhook,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	// webhook 204 No Content = 成功
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(discord{}) }

func main() {}
