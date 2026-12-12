package main

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

// wecom_bot 两种形态：
//   - 群机器人 webhook 出站（webhook_url；text/markdown/image/JSON 透传）
//   - 智能机器人 AIBot（bot_id+bot_secret）：host WebSocket 长连接收消息，
//     按回调 req_id 回复（AIBot 只接受带该 req_id 的 aibot_respond_msg）
//
// WS handle / 最近回调 req_id 存 host 进程内 state KV：receive 实例写，
// 发送池实例（另一个 guest 实例）读——两者不共享 guest 内存。
const defaultWecomWSURL = "wss://openws.work.weixin.qq.com"

type wecomBot struct {
	handle          int32
	pingOutstanding int
	lastPingMS      int64
}

func (*wecomBot) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "wecom_bot",
		DisplayName: "企业微信机器人", Version: "1.1.0",
		Description:  "群机器人 webhook + 智能机器人 AIBot WebSocket 双向",
		Capabilities: bot.Capabilities{Send: true, Receive: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "webhook_url", Label: "Webhook URL", Type: "password"},
			{Key: "msg_type", Label: "Message Type", Type: "select", Options: []string{"markdown", "text", "image"}, Default: "markdown"},
			{Key: "bot_id", Label: "AIBot ID", Type: "string", Help: "智能机器人接收/回复需要"},
			{Key: "bot_secret", Label: "AIBot Secret", Type: "password"},
			{Key: "ws_url", Label: "WS URL", Type: "string", Help: "默认 wss://openws.work.weixin.qq.com"},
		},
		SecretFields:    []string{"webhook_url", "bot_secret"},
		ReceiveRequired: []string{"bot_id", "bot_secret"},
	}
}

func (*wecomBot) Validate(cfg map[string]any) error {
	wh, _ := cfg["webhook_url"].(string)
	botID, _ := cfg["bot_id"].(string)
	secret, _ := cfg["bot_secret"].(string)
	if strings.TrimSpace(wh) == "" && (botID == "" || secret == "") {
		return fmt.Errorf("webhook_url or bot_id+bot_secret is required")
	}
	if (botID == "") != (secret == "") {
		return fmt.Errorf("bot_id and bot_secret must be provided together")
	}
	return nil
}

// buildWecomPayload 与 v1 语义一致：
//   - 内容已是完整消息 JSON（顶层含 msgtype）→ 直接透传（news/file/template_card 等）
//   - msg_type=image 且内容为原始 base64 → 补 md5 组装 image 载荷
//   - 其余按 {msgtype: mt, mt: {content: ...}} 包装
func buildWecomPayload(msgType, content string) (map[string]any, error) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "{") {
		var m map[string]any
		if err := json.Unmarshal([]byte(trimmed), &m); err == nil {
			if _, ok := m["msgtype"]; ok {
				return m, nil
			}
			if _, ok := m["msg_type"]; ok {
				return m, nil
			}
		}
	}
	if msgType == "" {
		msgType = "markdown"
	}
	if msgType == "image" {
		sum := md5.Sum([]byte(content))
		return map[string]any{
			"msgtype": "image",
			"image": map[string]string{
				"base64": base64.StdEncoding.EncodeToString([]byte(content)),
				"md5":    hex.EncodeToString(sum[:]),
			},
		}, nil
	}
	return map[string]any{
		"msgtype": msgType,
		msgType:   map[string]any{"content": content},
	}, nil
}

// ---- AIBot WebSocket 协议 ----

type wsFrame struct {
	Cmd     string `json:"cmd,omitempty"`
	Headers struct {
		ReqID string `json:"req_id"`
	} `json:"headers"`
	Body    json.RawMessage `json:"body,omitempty"`
	ErrCode int             `json:"errcode,omitempty"`
	ErrMsg  string          `json:"errmsg,omitempty"`
}

type callbackBody struct {
	MsgID    string `json:"msgid"`
	ChatID   string `json:"chatid"`
	ChatType string `json:"chattype"`
	From     struct {
		UserID string `json:"userid"`
	} `json:"from"`
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
}

func newReqID(cmd string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%d_%s", cmd, time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func wsKey(botID string) string   { return "ws:" + botID }
func reqKey(botID string) string  { return "req:" + botID }
func chatKey(botID string) string { return "chat:" + botID }

func wecomCredentials(cfg map[string]any) (botID, secret, wsURL string) {
	botID, _ = cfg["bot_id"].(string)
	secret, _ = cfg["bot_secret"].(string)
	wsURL, _ = cfg["ws_url"].(string)
	if strings.TrimSpace(wsURL) == "" {
		wsURL = defaultWecomWSURL
	}
	return botID, secret, wsURL
}

func writeFrame(handle int32, cmd, reqID string, body any) error {
	f := wsFrame{Cmd: cmd}
	f.Headers.ReqID = reqID
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		f.Body = raw
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return bot.WSWrite(handle, data)
}

// connectAIBot 建连 + aibot_subscribe 握手；失败时关闭连接。
func connectAIBot(ctx context.Context, botID, secret, wsURL string) (int32, error) {
	handle, err := bot.WSOpen(bot.WSRequest{URL: wsURL, AllowLoopback: true})
	if err != nil {
		return 0, err
	}
	if err := writeFrame(handle, "aibot_subscribe", newReqID("aibot_subscribe"), map[string]any{
		"bot_id": botID, "secret": secret,
	}); err != nil {
		bot.WSClose(handle)
		return 0, err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		data, err := bot.WSRead(handle, time.Until(deadline))
		if err != nil {
			bot.WSClose(handle)
			return 0, err
		}
		if data == nil {
			break
		}
		var f wsFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		if strings.HasPrefix(f.Headers.ReqID, "aibot_subscribe") {
			if f.ErrCode != 0 {
				bot.WSClose(handle)
				return 0, fmt.Errorf("aibot_subscribe errcode=%d %s", f.ErrCode, f.ErrMsg)
			}
			return handle, nil
		}
	}
	bot.WSClose(handle)
	return 0, fmt.Errorf("aibot_subscribe timeout")
}

func (w *wecomBot) ensureHandle(ctx context.Context, botID, secret, wsURL string) (int32, error) {
	if w.handle > 0 {
		return w.handle, nil
	}
	if v, ok := bot.StateGet(wsKey(botID)); ok && v != "" {
		if n, err := strconv.ParseInt(v, 10, 32); err == nil && n > 0 {
			w.handle = int32(n)
			return w.handle, nil
		}
	}
	handle, err := connectAIBot(ctx, botID, secret, wsURL)
	if err != nil {
		return 0, err
	}
	w.handle = handle
	_ = bot.StateSet(wsKey(botID), strconv.FormatInt(int64(handle), 10))
	return handle, nil
}

func (w *wecomBot) dropHandle(botID string) {
	if w.handle > 0 {
		bot.WSClose(w.handle)
		w.handle = 0
	}
	_ = bot.StateSet(wsKey(botID), "")
	w.pingOutstanding = 0
	w.lastPingMS = 0
}

func (w *wecomBot) maybePing(handle int32, botID string) error {
	now := time.Now().UnixMilli()
	if w.lastPingMS != 0 && now-w.lastPingMS < 25000 {
		return nil
	}
	if w.pingOutstanding >= 2 {
		w.dropHandle(botID)
		return fmt.Errorf("aibot heartbeat timeout")
	}
	w.pingOutstanding++
	w.lastPingMS = now
	if err := writeFrame(handle, "ping", newReqID("ping"), nil); err != nil {
		w.dropHandle(botID)
		return err
	}
	return nil
}

// Receive 单次有界读循环：只投递文本消息；非回调帧（订阅/心跳/回复 ack）忽略。
func (w *wecomBot) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	botID, secret, wsURL := wecomCredentials(req.Config)
	if botID == "" || secret == "" {
		return nil, fmt.Errorf("bot_id and bot_secret are required for receive")
	}
	handle, err := w.ensureHandle(ctx, botID, secret, wsURL)
	if err != nil {
		return nil, err
	}
	if err := w.maybePing(handle, botID); err != nil {
		return nil, err
	}

	deadline := time.Now().Add(time.Duration(req.TimeoutMS) * time.Millisecond)
	for time.Now().Before(deadline) {
		slice := time.Until(deadline)
		if slice > 10*time.Second {
			slice = 10 * time.Second
		}
		data, err := bot.WSRead(handle, slice)
		if err != nil {
			w.dropHandle(botID)
			return nil, err
		}
		if data == nil {
			if err := w.maybePing(handle, botID); err != nil {
				return nil, err
			}
			continue
		}
		var f wsFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		if strings.HasPrefix(f.Headers.ReqID, "ping") {
			w.pingOutstanding = 0
			continue
		}
		switch f.Cmd {
		case "aibot_msg_callback":
			var body callbackBody
			if json.Unmarshal(f.Body, &body) != nil {
				continue
			}
			chatID := body.ChatID
			if chatID == "" {
				chatID = body.From.UserID
			}
			if f.Headers.ReqID != "" {
				_ = bot.StateSet(reqKey(botID), f.Headers.ReqID)
				_ = bot.StateSet(chatKey(botID), chatID)
			}
			if body.MsgType != "text" || strings.TrimSpace(body.Text.Content) == "" {
				continue
			}
			return []bot.InboundMessage{{
				ChatID:       chatID,
				FromID:       body.From.UserID,
				FromName:     body.From.UserID,
				Content:      body.Text.Content,
				Raw:          body.MsgID,
				ReceivedAtMS: time.Now().UnixMilli(),
			}}, nil
		case "aibot_event_callback":
			var ev struct {
				Event struct {
					EventType string `json:"eventtype"`
				} `json:"event"`
			}
			if json.Unmarshal(f.Body, &ev) == nil && ev.Event.EventType == "disconnected_event" {
				w.dropHandle(botID)
				return nil, fmt.Errorf("aibot disconnected by server (another connection?)")
			}
		}
	}
	return nil, nil
}

// replyAIBot 用最近回调的 req_id 回复（AIBot 只接受带该 req_id 的 respond 帧）。
func replyAIBot(cfg map[string]any, content string) error {
	botID, _, _ := wecomCredentials(cfg)
	handleStr, ok := bot.StateGet(wsKey(botID))
	if !ok || handleStr == "" {
		return fmt.Errorf("no active aibot websocket session")
	}
	reqID, ok := bot.StateGet(reqKey(botID))
	if !ok || reqID == "" {
		return fmt.Errorf("no pending aibot callback to reply to (wait for an inbound message)")
	}
	n, err := strconv.ParseInt(handleStr, 10, 32)
	if err != nil || n <= 0 {
		return fmt.Errorf("invalid aibot websocket handle")
	}
	handle := int32(n)
	if err := writeFrame(handle, "aibot_respond_msg", reqID, map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]any{"content": content},
	}); err != nil {
		bot.WSClose(handle)
		_ = bot.StateSet(wsKey(botID), "")
		return err
	}
	return nil
}

func (wecomBot) sendWebhook(ctx context.Context, webhook, msgType, content string) (bot.SendResponse, error) {
	payload, err := buildWecomPayload(msgType, content)
	if err != nil {
		return bot.SendResponse{}, err
	}
	body, _ := json.Marshal(payload)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method:  http.MethodPost,
		URL:     webhook,
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func (wecomBot) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	webhook, _ := req.Config["webhook_url"].(string)
	msgType, _ := req.Config["msg_type"].(string)
	botID, secret, _ := wecomCredentials(req.Config)

	// 媒体附件：群机器人图片（base64+md5，与钉钉同构）；AIBot 会话只支持 text/markdown
	if b64, _ := req.Message.Metadata["media_base64"].(string); b64 != "" {
		if strings.TrimSpace(webhook) == "" {
			return bot.SendResponse{}, fmt.Errorf("media requires webhook_url (aibot reply is text/markdown only)")
		}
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
			Method: http.MethodPost, URL: webhook,
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    mediaBody,
		})
		if err != nil {
			return bot.SendResponse{}, err
		}
		return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
	}

	// AIBot 回执优先：有活跃 WS 会话时按最近回调 req_id 回复
	if botID != "" && secret != "" {
		if hs, ok := bot.StateGet(wsKey(botID)); ok && hs != "" {
			if err := replyAIBot(req.Config, req.Message.Content); err != nil {
				return bot.SendResponse{}, err
			}
			return bot.SendResponse{StatusCode: 200, Body: `{"via":"aibot_ws"}`}, nil
		}
	}
	if strings.TrimSpace(webhook) != "" {
		return wecomBot{}.sendWebhook(ctx, webhook, msgType, req.Message.Content)
	}
	return bot.SendResponse{}, fmt.Errorf("no aibot session to reply and webhook_url is empty")
}

func init() { bot.Serve(&wecomBot{}) }

func main() {}
