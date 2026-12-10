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

// mattermost 用 create_at 毫秒游标轮询频道 posts；首个 Receive 从当前时刻开始
// （不回放历史）。用户展示名按 user_id 懒加载缓存。
type mattermost struct {
	initial bool
	since   int64
	selfID  string
	names   map[string]string
}

func (mattermost) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "mattermost",
		DisplayName: "Mattermost", Version: "1.1.0",
		Description:  "Mattermost REST API /api/v4/posts + 频道 posts 轮询",
		Capabilities: bot.Capabilities{Send: true, Receive: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "server_url", Label: "Server URL", Type: "string", Required: true},
			{Key: "access_token", Label: "Access Token", Type: "password", Required: true},
			{Key: "channel_id", Label: "Channel ID", Type: "string", Required: true, Help: "仅接受该频道的消息"},
		},
		SecretFields: []string{"access_token"},
	}
}

func (mattermost) Validate(cfg map[string]any) error {
	for _, k := range []string{"server_url", "access_token", "channel_id"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	return nil
}

func (mattermost) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	base, _ := req.Config["server_url"].(string)
	token, _ := req.Config["access_token"].(string)
	channelID, _ := req.Config["channel_id"].(string)
	endpoint := strings.TrimRight(base, "/") + "/api/v4/posts"
	body, _ := json.Marshal(map[string]any{
		"channel_id": channelID, "message": req.Message.Content,
	})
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

type mmPost struct {
	ID        string `json:"id"`
	CreateAt  int64  `json:"create_at"`
	UserID    string `json:"user_id"`
	Message   string `json:"message"`
	Type      string `json:"type"`
	ChannelID string `json:"channel_id"`
}

type mmPosts struct {
	Order []string          `json:"order"`
	Posts map[string]mmPost `json:"posts"`
}

type mmUser struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

func mmGet(ctx context.Context, base, token, path string) (int, []byte, error) {
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: http.MethodGet, URL: strings.TrimRight(base, "/") + path,
		Headers:       map[string]string{"Authorization": "Bearer " + token},
		TimeoutMS:     5000,
		AllowLoopback: true,
	})
	if err != nil {
		return 0, nil, err
	}
	return resp.Status, resp.Body, nil
}

func (m *mattermost) userName(ctx context.Context, base, token, userID string) string {
	if m.names == nil {
		m.names = map[string]string{}
	}
	if name, ok := m.names[userID]; ok {
		return name
	}
	status, body, err := mmGet(ctx, base, token, "/api/v4/users/"+url.PathEscape(userID))
	name := userID
	if err == nil && status == http.StatusOK {
		var u mmUser
		if json.Unmarshal(body, &u) == nil {
			if n := strings.TrimSpace(u.FirstName + " " + u.LastName); n != "" {
				name = n
			} else if u.Username != "" {
				name = u.Username
			}
		}
	}
	m.names[userID] = name
	return name
}

func (m *mattermost) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	base, _ := req.Config["server_url"].(string)
	token, _ := req.Config["access_token"].(string)
	channelID, _ := req.Config["channel_id"].(string)

	if m.selfID == "" {
		status, body, err := mmGet(ctx, base, token, "/api/v4/users/me")
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("users/me status=%d", status)
		}
		var me mmUser
		if err := json.Unmarshal(body, &me); err != nil {
			return nil, fmt.Errorf("parse users/me: %w", err)
		}
		m.selfID = me.ID
	}
	if !m.initial {
		m.since = time.Now().UnixMilli()
		m.initial = true
		return nil, nil
	}

	q := url.Values{}
	q.Set("since", strconv.FormatInt(m.since, 10))
	q.Set("per_page", "60")
	status, body, err := mmGet(ctx, base, token,
		"/api/v4/channels/"+url.PathEscape(channelID)+"/posts?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("channel posts status=%d body=%s", status, strings.TrimSpace(string(body)))
	}
	var out mmPosts
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse channel posts: %w", err)
	}

	prev := m.since
	msgs := make([]bot.InboundMessage, 0, len(out.Order))
	for _, id := range out.Order {
		p, ok := out.Posts[id]
		if !ok {
			continue
		}
		if p.CreateAt > m.since {
			m.since = p.CreateAt
		}
		if p.CreateAt <= prev || p.UserID == m.selfID || p.Type != "" || strings.TrimSpace(p.Message) == "" {
			continue
		}
		msgs = append(msgs, bot.InboundMessage{
			ChatID:       p.ChannelID,
			FromID:       p.UserID,
			FromName:     m.userName(ctx, base, token, p.UserID),
			Content:      p.Message,
			Raw:          p.ID,
			ReceivedAtMS: p.CreateAt,
		})
	}
	return msgs, nil
}

func init() { bot.Serve(&mattermost{}) }

func main() {}
