package main

import (
	"context"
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

var telegramAPIBase = "https://api.telegram.org"

// telegram 的 offset 是实例级长轮询游标：host 为每个通道独占一个 receive 实例，
// 游标不会被发送池的并发调用打乱。
type telegram struct {
	offset int64
}

func (telegram) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "telegram",
		DisplayName: "Telegram Bot", Version: "1.1.0", Description: "Telegram sendMessage + getUpdates",
		Capabilities: bot.Capabilities{Send: true, Receive: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "bot_token", Label: "Bot Token", Type: "password", Required: true},
			{Key: "chat_id", Label: "Chat ID", Type: "string", Required: true, Help: "仅接受该聊天的消息"},
		},
		SecretFields: []string{"bot_token"},
	}
}

func (telegram) Validate(cfg map[string]any) error {
	if s, _ := cfg["bot_token"].(string); s == "" {
		return fmt.Errorf("bot_token is required")
	}
	if s, _ := cfg["chat_id"].(string); s == "" {
		return fmt.Errorf("chat_id is required")
	}
	return nil
}

// buildMultipart 手工拼 multipart/form-data（Telegram sendPhoto 需要文件 part）。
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

func (telegram) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, _ := req.Config["bot_token"].(string)
	chatID, _ := req.Config["chat_id"].(string)

	// 媒体附件：sendPhoto（multipart 文件 part）
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return bot.SendResponse{}, fmt.Errorf("invalid media_base64: %w", err)
		}
		filename, _ := req.Message.Metadata["media_name"].(string)
		if filename == "" {
			filename = "file"
		}
		body, ctype := buildMultipart(map[string]string{"chat_id": chatID}, "photo", filename, raw)
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost, URL: telegramAPIBase + "/bot" + token + "/sendPhoto",
			Headers: map[string]string{"Content-Type": ctype}, Body: body,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	body, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     telegramAPIBase + "/bot" + token + "/sendMessage",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

type tgUser struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type tgChat struct {
	ID int64 `json:"id"`
}

type tgMessage struct {
	MessageID int64   `json:"message_id"`
	From      *tgUser `json:"from"`
	Chat      *tgChat `json:"chat"`
	Text      string  `json:"text"`
	Date      int64   `json:"date"`
}

type tgUpdate struct {
	UpdateID int64      `json:"update_id"`
	Message  *tgMessage `json:"message"`
}

type tgUpdates struct {
	OK          bool       `json:"ok"`
	Description string     `json:"description"`
	Result      []tgUpdate `json:"result"`
}

// Receive 一次 getUpdates 长轮询（timeout 秒），只放行配置 chat_id 的人类文本消息。
func (t *telegram) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	token, _ := req.Config["bot_token"].(string)
	chatID, _ := req.Config["chat_id"].(string)
	timeoutSec := int(req.TimeoutMS / 1000)
	if timeoutSec < 1 {
		timeoutSec = 1
	}

	q := url.Values{}
	q.Set("timeout", strconv.Itoa(timeoutSec))
	q.Set("allowed_updates", `["message"]`)
	if t.offset > 0 {
		q.Set("offset", strconv.FormatInt(t.offset, 10))
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:    http.MethodGet,
		URL:       telegramAPIBase + "/bot" + token + "/getUpdates?" + q.Encode(),
		TimeoutMS: int(req.TimeoutMS) + 5000,
	})
	if err != nil {
		return nil, err
	}
	var out tgUpdates
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, fmt.Errorf("parse getUpdates: %w", err)
	}
	if resp.Status != http.StatusOK || !out.OK {
		return nil, fmt.Errorf("getUpdates status=%d %s", resp.Status, strings.TrimSpace(out.Description))
	}

	msgs := make([]bot.InboundMessage, 0, len(out.Result))
	for _, u := range out.Result {
		// 无论是否放行都推进游标，避免被过滤的消息反复投递
		if u.UpdateID >= t.offset {
			t.offset = u.UpdateID + 1
		}
		m := u.Message
		if m == nil || m.Chat == nil || strings.TrimSpace(m.Text) == "" {
			continue
		}
		if m.From != nil && m.From.IsBot {
			continue
		}
		if chatID != "" && strconv.FormatInt(m.Chat.ID, 10) != chatID {
			continue
		}
		var fromID, fromName string
		if m.From != nil {
			fromID = strconv.FormatInt(m.From.ID, 10)
			fromName = strings.TrimSpace(m.From.FirstName + " " + m.From.LastName)
			if fromName == "" {
				fromName = m.From.Username
			}
			if fromName == "" {
				fromName = fromID
			}
		}
		msgs = append(msgs, bot.InboundMessage{
			ChatID:       strconv.FormatInt(m.Chat.ID, 10),
			FromID:       fromID,
			FromName:     fromName,
			Content:      m.Text,
			ReceivedAtMS: m.Date * 1000,
		})
	}
	return msgs, nil
}

func init() { bot.Serve(&telegram{}) }

func main() {}
