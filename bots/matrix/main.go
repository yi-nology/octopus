package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

// matrix 的 since token 是实例级长轮询游标；首个 Receive 只做初始 sync 取
// next_batch（不投递历史 backlog），此后增量投递。
type matrix struct {
	since  string
	selfID string
}

func (matrix) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "matrix",
		DisplayName: "Matrix", Version: "1.1.0", Description: "Matrix send/m.room.message + /sync",
		Capabilities: bot.Capabilities{Send: true, Receive: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "homeserver_url", Label: "Homeserver URL", Type: "string", Required: true},
			{Key: "access_token", Label: "Access Token", Type: "password", Required: true},
			{Key: "room_id", Label: "Room ID", Type: "string", Required: true, Help: "仅接受该房间的消息"},
		},
		SecretFields: []string{"access_token"},
	}
}

func (matrix) Validate(cfg map[string]any) error {
	for _, k := range []string{"homeserver_url", "access_token", "room_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	return nil
}

func (matrix) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	base, _ := req.Config["homeserver_url"].(string)
	token, _ := req.Config["access_token"].(string)
	roomID, _ := req.Config["room_id"].(string)
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	txnID := strconv.FormatInt(time.Now().UnixNano(), 10)
	endpoint := base + "/_matrix/client/v3/rooms/" + url.PathEscape(roomID) + "/send/m.room.message/" + txnID
	body, _ := json.Marshal(map[string]any{"msgtype": "m.text", "body": req.Message.Content})
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodPost, URL: endpoint,
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + token,
		},
		Body:          body,
		AllowLoopback: true,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

type matrixEvent struct {
	Type           string `json:"type"`
	Sender         string `json:"sender"`
	EventID        string `json:"event_id"`
	OriginServerTS int64  `json:"origin_server_ts"`
	Content        struct {
		MsgType string `json:"msgtype"`
		Body    string `json:"body"`
	} `json:"content"`
}

type matrixSync struct {
	NextBatch string `json:"next_batch"`
	Rooms     struct {
		Join map[string]struct {
			Timeline struct {
				Events []matrixEvent `json:"events"`
			} `json:"timeline"`
		} `json:"join"`
	} `json:"rooms"`
}

func (m *matrix) receive(ctx context.Context, base, token, roomID string, timeout time.Duration) ([]bot.InboundMessage, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if m.selfID == "" {
		resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
			Method: http.MethodGet, URL: base + "/_matrix/client/v3/account/whoami",
			Headers:       map[string]string{"Authorization": "Bearer " + token},
			TimeoutMS:     5000,
			AllowLoopback: true,
		})
		if err != nil {
			return nil, err
		}
		if resp.Status != http.StatusOK {
			return nil, fmt.Errorf("whoami status=%d", resp.Status)
		}
		var who struct {
			UserID string `json:"user_id"`
		}
		if err := json.Unmarshal(resp.Body, &who); err != nil {
			return nil, fmt.Errorf("parse whoami: %w", err)
		}
		m.selfID = who.UserID
	}

	q := url.Values{}
	q.Set("timeout", strconv.Itoa(int(timeout/time.Second)))
	q.Set("filter", `{"room":{"timeline":{"limit":50}}}`)
	if m.since != "" {
		q.Set("since", m.since)
	}
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodGet, URL: base + "/_matrix/client/v3/sync?" + q.Encode(),
		Headers:       map[string]string{"Authorization": "Bearer " + token},
		TimeoutMS:     int(timeout/time.Millisecond) + 5000,
		AllowLoopback: true,
	})
	if err != nil {
		return nil, err
	}
	var out matrixSync
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, fmt.Errorf("parse sync: %w", err)
	}
	if resp.Status != http.StatusOK {
		return nil, fmt.Errorf("sync status=%d body=%s", resp.Status, strings.TrimSpace(string(resp.Body)))
	}

	initial := m.since == ""
	m.since = out.NextBatch
	if initial {
		// 首个 sync 只取游标，不投递历史消息（避免重启后回放旧指令）
		return nil, nil
	}

	msgs := make([]bot.InboundMessage, 0, 4)
	for rid, room := range out.Rooms.Join {
		if roomID != "" && rid != roomID {
			continue
		}
		for _, ev := range room.Timeline.Events {
			if ev.Type != "m.room.message" || strings.TrimSpace(ev.Content.Body) == "" {
				continue
			}
			if ev.Content.MsgType != "m.text" && ev.Content.MsgType != "m.notice" {
				continue
			}
			if ev.Sender == m.selfID || ev.Sender == "" {
				continue
			}
			msgs = append(msgs, bot.InboundMessage{
				ChatID:       rid,
				FromID:       ev.Sender,
				FromName:     ev.Sender,
				Content:      ev.Content.Body,
				Raw:          ev.EventID,
				ReceivedAtMS: ev.OriginServerTS,
			})
		}
	}
	return msgs, nil
}

func (m *matrix) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	base, _ := req.Config["homeserver_url"].(string)
	token, _ := req.Config["access_token"].(string)
	roomID, _ := req.Config["room_id"].(string)
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	if timeout < time.Second {
		timeout = time.Second
	}
	return m.receive(ctx, base, token, roomID, timeout)
}

func init() { bot.Serve(&matrix{}) }

func main() {}
