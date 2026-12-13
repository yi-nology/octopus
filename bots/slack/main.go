package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

var slackAPIBase = "https://slack.com/api"

// slack 支持两种模式：webhook_url 仅出站；bot_token+channel 出站 + receive
// （conversations.history 轮询）。manifest receive_required 保证 webhook-only
// 通道不会启动收消息循环。
type slack struct {
	selfID      string
	lastTS      string
	initialized bool
}

func (*slack) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "slack",
		DisplayName: "Slack", Version: "1.1.0",
		Description:  "Incoming Webhook / chat.postMessage + conversations.history 轮询",
		Capabilities: bot.Capabilities{Send: true, Receive: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "string"},
			{Key: "bot_token", Label: "Bot Token", Type: "password", Help: "receive 需要，且需 channels:history/groups:history 权限"},
			{Key: "channel", Label: "Channel", Type: "string", Help: "receive 需频道 ID（C…）；postMessage 也接受 #name"},
		},
		SecretFields:    []string{"webhook_url", "bot_token"},
		ReceiveRequired: []string{"bot_token", "channel"},
	}
}

func (*slack) Validate(cfg map[string]any) error {
	wh, _ := cfg["webhook_url"].(string)
	token, _ := cfg["bot_token"].(string)
	if wh == "" && token == "" {
		return fmt.Errorf("webhook_url or bot_token is required")
	}
	if token != "" {
		if ch, _ := cfg["channel"].(string); ch == "" {
			return fmt.Errorf("channel is required when using bot_token")
		}
	}
	return nil
}

// sendMedia 文件上传走 files.getUploadURLExternal 三步（files.upload 已废弃）：
// ① 换 upload_url+file_id → ② POST 原始字节到 upload_url → ③ completeUploadExternal
// 分享到频道（initial_comment 带正文）。webhook 模式不支持上传，直接报错。
func slackSendMedia(ctx context.Context, token, channel, content string, raw []byte, filename string) (bot.SendResponse, error) {
	if token == "" {
		return bot.SendResponse{}, fmt.Errorf("media upload requires bot_token (webhook cannot upload files)")
	}
	if filename == "" {
		filename = "file"
	}
	q := url.Values{}
	q.Set("filename", filename)
	q.Set("length", strconv.Itoa(len(raw)))
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:    http.MethodPost,
		URL:       slackAPIBase + "/files.getUploadURLExternal?" + q.Encode(),
		Headers:   map[string]string{"Authorization": "Bearer " + token},
		TimeoutMS: 15000,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	var got struct {
		OK        bool   `json:"ok"`
		Error     string `json:"error"`
		UploadURL string `json:"upload_url"`
		FileID    string `json:"file_id"`
	}
	if err := json.Unmarshal(resp.Body, &got); err != nil {
		return bot.SendResponse{}, fmt.Errorf("parse files.getUploadURLExternal: %w", err)
	}
	if resp.Status < 200 || resp.Status >= 300 || !got.OK || got.UploadURL == "" || got.FileID == "" {
		return bot.SendResponse{}, fmt.Errorf("files.getUploadURLExternal status=%d %s", resp.Status, got.Error)
	}
	up, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: got.UploadURL,
		Headers: map[string]string{"Content-Type": "application/octet-stream"},
		Body:    raw, TimeoutMS: 30000,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	if up.Status < 200 || up.Status >= 300 {
		return bot.SendResponse{}, fmt.Errorf("file upload to slack storage status=%d", up.Status)
	}
	complete, _ := json.Marshal(map[string]any{
		"files":           []map[string]string{{"id": got.FileID, "title": filename}},
		"channel_id":      channel,
		"initial_comment": content,
	})
	resp, err = bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: slackAPIBase + "/files.completeUploadExternal",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + token,
		},
		Body: complete, TimeoutMS: 15000,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	var done struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(resp.Body, &done)
	if resp.Status < 200 || resp.Status >= 300 || !done.OK {
		return bot.SendResponse{}, fmt.Errorf("files.completeUploadExternal status=%d %s", resp.Status, done.Error)
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func (*slack) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	webhook, _ := req.Config["webhook_url"].(string)
	token, _ := req.Config["bot_token"].(string)
	channel, _ := req.Config["channel"].(string)

	// 媒体附件：文件上传（bot_token 三步流程；webhook 不支持）
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return bot.SendResponse{}, fmt.Errorf("invalid media_base64: %w", err)
		}
		filename, _ := req.Message.Metadata["media_name"].(string)
		return slackSendMedia(ctx, token, channel, req.Message.Content, raw, filename)
	}

	if token != "" {
		body, _ := json.Marshal(map[string]any{"channel": channel, "text": req.Message.Content})
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodPost, URL: slackAPIBase + "/chat.postMessage",
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bearer " + token,
			},
			Body: body,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	if webhook == "" {
		return bot.SendResponse{}, fmt.Errorf("webhook_url is required")
	}
	body, _ := json.Marshal(map[string]any{"text": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: webhook,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

type slackMessage struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	User    string `json:"user"`
	BotID   string `json:"bot_id"`
	Text    string `json:"text"`
	TS      string `json:"ts"`
}

type slackHistory struct {
	OK       bool           `json:"ok"`
	Error    string         `json:"error"`
	Needed   string         `json:"needed"`
	Messages []slackMessage `json:"messages"`
}

func slackGet(ctx context.Context, token, apiMethod string) (int, []byte, error) {
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:        http.MethodGet,
		URL:           slackAPIBase + "/" + apiMethod,
		Headers:       map[string]string{"Authorization": "Bearer " + token},
		TimeoutMS:     10000,
		AllowLoopback: true,
	})
	if err != nil {
		return 0, nil, err
	}
	return resp.Status, resp.Body, nil
}

func (s *slack) authTest(ctx context.Context, token string) error {
	status, body, err := slackGet(ctx, token, "auth.test")
	if err != nil {
		return err
	}
	var out struct {
		OK     bool   `json:"ok"`
		Error  string `json:"error"`
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("parse auth.test: %w", err)
	}
	if status != http.StatusOK || !out.OK {
		return fmt.Errorf("auth.test status=%d %s", status, out.Error)
	}
	s.selfID = out.UserID
	return nil
}

func (*slack) history(ctx context.Context, token, channel, oldest string, limit int) ([]slackMessage, error) {
	q := url.Values{}
	q.Set("channel", channel)
	q.Set("limit", strconv.Itoa(limit))
	if oldest != "" && oldest != "0" {
		q.Set("oldest", oldest)
		q.Set("inclusive", "false")
	}
	status, body, err := slackGet(ctx, token, "conversations.history?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var out slackHistory
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse conversations.history: %w", err)
	}
	if status != http.StatusOK || !out.OK {
		return nil, fmt.Errorf("conversations.history status=%d %s needed=%s", status, out.Error, out.Needed)
	}
	return out.Messages, nil
}

func tsValue(ts string) float64 {
	v, _ := strconv.ParseFloat(ts, 64)
	return v
}

// Receive 轮询 conversations.history：首轮只取游标（不回放），此后按 oldest
// 增量拉取；过滤自身/机器人/子类型事件与非文本消息。
func (s *slack) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	token, _ := req.Config["bot_token"].(string)
	channel, _ := req.Config["channel"].(string)
	if token == "" || channel == "" {
		return nil, fmt.Errorf("bot_token and channel are required for receive")
	}
	if s.selfID == "" {
		if err := s.authTest(ctx, token); err != nil {
			return nil, err
		}
	}

	if !s.initialized {
		latest, err := s.history(ctx, token, channel, "", 1)
		if err != nil {
			return nil, err
		}
		if len(latest) > 0 && tsValue(latest[0].TS) > 0 {
			s.lastTS = latest[0].TS
		} else {
			// 空频道：从当前时刻起，避免把历史消息当 backlog 回放
			s.lastTS = fmt.Sprintf("%d.000000", time.Now().Unix())
		}
		s.initialized = true
		return nil, nil
	}

	msgs, err := s.history(ctx, token, channel, s.lastTS, 50)
	if err != nil {
		return nil, err
	}
	sort.Slice(msgs, func(i, j int) bool { return tsValue(msgs[i].TS) < tsValue(msgs[j].TS) })

	maxTS := tsValue(s.lastTS)
	out := make([]bot.InboundMessage, 0, len(msgs))
	for _, m := range msgs {
		ts := tsValue(m.TS)
		if ts <= tsValue(s.lastTS) {
			continue
		}
		if ts > maxTS {
			maxTS = ts
		}
		if m.Type != "message" || m.Subtype != "" || m.BotID != "" || m.User == "" || m.User == s.selfID {
			continue
		}
		text := strings.TrimSpace(m.Text)
		if text == "" {
			continue
		}
		out = append(out, bot.InboundMessage{
			ChatID:       channel,
			FromID:       m.User,
			FromName:     m.User,
			Content:      text,
			Raw:          m.TS,
			ReceivedAtMS: int64(ts * 1000),
		})
	}
	if maxTS > tsValue(s.lastTS) {
		s.lastTS = strconv.FormatFloat(maxTS, 'f', 6, 64)
	}
	return out, nil
}

func init() { bot.Serve(&slack{}) }

func main() {}
