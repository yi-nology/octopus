package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

// 微信 ClawBot（iLink 智联协议）双向 bot。
//
// 出站必须携带该联系人最近一条入站消息的 context_token；token 由 receive
// 实例写入 host 进程内 state KV（按插件名隔离），发送池实例按
// bot_token+to_user_id 读取——两条路径不共享 guest 内存。
var weixinBaseURL = "https://ilinkai.weixin.qq.com"

type weixinClaw struct {
	cursor      string
	initialized bool
}

func (*weixinClaw) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "weixin_claw",
		DisplayName: "微信 ClawBot", Version: "1.0.0",
		Description:  "微信 iLink 个人号双向 bot（getupdates 长轮询 + sendmessage）",
		Capabilities: bot.Capabilities{Send: true, Receive: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "bot_token", Label: "Bot Token", Type: "password", Required: true, Help: "扫码绑定后获得"},
			{Key: "to_user_id", Label: "目标用户 ID", Type: "string", Required: true, Help: "仅接受/回复该联系人"},
			{Key: "base_url", Label: "API Base URL", Type: "string", Help: "默认 https://ilinkai.weixin.qq.com"},
		},
		SecretFields: []string{"bot_token"},
	}
}

func (*weixinClaw) Validate(cfg map[string]any) error {
	for _, k := range []string{"bot_token", "to_user_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	return nil
}

func configStrings(cfg map[string]any) (token, toUser, base string) {
	token, _ = cfg["bot_token"].(string)
	toUser, _ = cfg["to_user_id"].(string)
	base, _ = cfg["base_url"].(string)
	if strings.TrimSpace(base) == "" {
		base = weixinBaseURL
	}
	return token, toUser, strings.TrimRight(strings.TrimSpace(base), "/")
}

func stateKey(token, userID string) string {
	return "ctx:" + token + "|" + userID
}

// ilink 固定请求头：X-WECHAT-UIN = 随机 uint32 十进制字符串的 base64（防重放，
// 随机源必须不可预测，走 crypto/rand）。
func randomUIN() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(binary.BigEndian.Uint32(b[:])), 10)))
}

func ilinkDo(ctx context.Context, cfg map[string]any, method, path string, payload any, timeoutMS int) (int, []byte, error) {
	token, _, base := configStrings(cfg)
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: method,
		URL:    base + path,
		Headers: map[string]string{
			"Content-Type":      "application/json",
			"AuthorizationType": "ilink_bot_token",
			"X-WECHAT-UIN":      randomUIN(),
			"Authorization":     "Bearer " + token,
		},
		Body:          body,
		TimeoutMS:     timeoutMS,
		AllowLoopback: true,
	})
	if err != nil {
		return 0, nil, err
	}
	return resp.Status, resp.Body, nil
}

type wxItem struct {
	Type     int `json:"type"`
	TextItem struct {
		Text string `json:"text"`
	} `json:"text_item"`
}

type wxMessage struct {
	FromUserID   string   `json:"from_user_id"`
	ToUserID     string   `json:"to_user_id"`
	MessageType  int      `json:"message_type"`
	ContextToken string   `json:"context_token"`
	ItemList     []wxItem `json:"item_list"`
}

func (m *wxMessage) text() string {
	for _, it := range m.ItemList {
		if it.Type == 1 {
			return it.TextItem.Text
		}
	}
	return ""
}

type wxUpdates struct {
	Ret           int         `json:"ret"`
	Msgs          []wxMessage `json:"msgs"`
	GetUpdatesBuf string      `json:"get_updates_buf"`
}

func (w *weixinClaw) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	_, toUser, _ := configStrings(req.Config)
	timeoutMS := int(req.TimeoutMS) + 5000
	if timeoutMS < 10000 {
		timeoutMS = 10000
	}
	status, body, err := ilinkDo(ctx, req.Config, http.MethodPost, "/ilink/bot/getupdates", map[string]any{
		"get_updates_buf": w.cursor,
		"base_info":       map[string]string{"channel_version": "1.0.2"},
	}, timeoutMS)
	if err != nil {
		return nil, err
	}
	var out wxUpdates
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse getupdates: %w", err)
	}
	if status != http.StatusOK || out.Ret != 0 {
		return nil, fmt.Errorf("getupdates status=%d ret=%d", status, out.Ret)
	}
	if out.GetUpdatesBuf != "" {
		w.cursor = out.GetUpdatesBuf
	}
	if !w.initialized {
		// 首批只取游标，跳过绑定/重启前积累的旧消息（避免回放旧指令）
		w.initialized = true
		return nil, nil
	}

	token, _, _ := configStrings(req.Config)
	msgs := make([]bot.InboundMessage, 0, len(out.Msgs))
	for _, m := range out.Msgs {
		text := strings.TrimSpace(m.text())
		if text == "" || (toUser != "" && m.FromUserID != toUser) {
			continue
		}
		if m.ContextToken != "" {
			// 逐消息 context_token：回复必须回带最新一条
			_ = bot.StateSet(stateKey(token, m.FromUserID), m.ContextToken)
		}
		msgs = append(msgs, bot.InboundMessage{
			ChatID:   m.FromUserID,
			FromID:   m.FromUserID,
			FromName: m.FromUserID,
			Content:  text,
		})
	}
	return msgs, nil
}

type wxSendResult struct {
	Ret int    `json:"ret"`
	Msg string `json:"msg"`
}

func (*weixinClaw) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	token, toUser, _ := configStrings(req.Config)
	if token == "" || toUser == "" {
		return bot.SendResponse{}, fmt.Errorf("bot_token and to_user_id are required")
	}
	ctxToken, ok := bot.StateGet(stateKey(token, toUser))
	if !ok || ctxToken == "" {
		return bot.SendResponse{}, fmt.Errorf("no context_token for %s yet (wait for an inbound message)", toUser)
	}
	status, body, err := ilinkDo(ctx, req.Config, http.MethodPost, "/ilink/bot/sendmessage", map[string]any{
		"msg": map[string]any{
			"to_user_id":    toUser,
			"message_type":  2,
			"message_state": 2,
			"context_token": ctxToken,
			"item_list": []map[string]any{
				{"type": 1, "text_item": map[string]string{"text": req.Message.Content}},
			},
		},
	}, 60000) // 发送不挂长轮询预算，给足 60s
	if err != nil {
		return bot.SendResponse{}, err
	}
	var out wxSendResult
	if err := json.Unmarshal(body, &out); err != nil {
		return bot.SendResponse{}, fmt.Errorf("parse sendmessage: %w", err)
	}
	if status != http.StatusOK || out.Ret != 0 {
		return bot.SendResponse{StatusCode: status, Body: string(body)},
			fmt.Errorf("sendmessage status=%d ret=%d msg=%s", status, out.Ret, out.Msg)
	}
	return bot.SendResponse{StatusCode: status, Body: string(body)}, nil
}

func init() { bot.Serve(&weixinClaw{}) }

func main() {}
