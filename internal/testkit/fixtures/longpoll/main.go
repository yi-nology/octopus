// Package main 是 receive ABI 的测试用长轮询 bot：GET poll_url 取消息，
// 服务端可阻塞至消息到达或超时（返回 {"messages":[...]}）。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

const name = "longpoll"

type config struct {
	PollURL string `json:"poll_url"`
	// HangOn204 测试用：收到 204 后故意挂起（触发 host 调用超时 → 实例重建）。
	HangOn204 bool `json:"hang_on_204"`
}

type pollResponse struct {
	Messages []bot.InboundMessage `json:"messages"`
}

type plugin struct{}

func init() { bot.Serve(plugin{}) }

func (plugin) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion:  bot.APIV1,
		ABIVersion:  1,
		Name:        name,
		DisplayName: "Long-poll fixture",
		Version:     "0.1.0",
		Description: "test-only long polling bot",
		Capabilities: bot.Capabilities{
			Send: true, Receive: true, Network: []string{"loopback"},
		},
		Config: []bot.ConfigField{
			{Key: "poll_url", Label: "Poll URL", Type: "string", Required: true},
			{Key: "hang_on_204", Label: "Hang on 204", Type: "boolean", Help: "test only"},
		},
	}
}

func (plugin) Validate(cfg map[string]any) error {
	var c config
	if err := bot.DecodeConfig(cfg, &c); err != nil {
		return err
	}
	if c.PollURL == "" {
		return fmt.Errorf("poll_url is required")
	}
	if _, err := url.Parse(c.PollURL); err != nil {
		return fmt.Errorf("invalid poll_url: %w", err)
	}
	return nil
}

func (plugin) Send(context.Context, bot.SendRequest) (bot.SendResponse, error) {
	return bot.SendResponse{StatusCode: 200, Body: `{"ok":true}`}, nil
}

func (plugin) Receive(ctx context.Context, req bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	_ = ctx
	var c config
	if err := bot.DecodeConfig(req.Config, &c); err != nil {
		return nil, err
	}
	timeoutMS := req.TimeoutMS
	if timeoutMS < 50 {
		timeoutMS = 50
	}
	u := c.PollURL + "?wait=" + strconv.FormatInt(timeoutMS, 10)
	resp, err := bot.HTTPDo(ctx, bot.HTTPRequest{
		Method: "GET", URL: u, TimeoutMS: int(timeoutMS) + 1000, AllowLoopback: true,
	})
	if err != nil {
		return nil, err
	}
	if resp.Status == 204 && c.HangOn204 {
		time.Sleep(10 * time.Second)
		return nil, nil
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("poll status %d", resp.Status)
	}
	var pr pollResponse
	if err := json.Unmarshal(resp.Body, &pr); err != nil {
		return nil, err
	}
	return pr.Messages, nil
}

func main() {}
