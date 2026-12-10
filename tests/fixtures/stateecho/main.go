// Package main 是 state KV 跨实例桥接的测试 bot：Receive 写状态，Send 读状态。
package main

import (
	"context"
	"fmt"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

const name = "stateecho"

type plugin struct {
	sent bool
}

func init() { bot.Serve(&plugin{}) }

func (*plugin) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: name,
		DisplayName: "State echo", Version: "0.1.0", Description: "test-only state KV bridge",
		Capabilities: bot.Capabilities{Send: true, Receive: true},
		Config: []bot.ConfigField{
			{Key: "key", Label: "State key", Type: "string", Required: true},
		},
	}
}

func (*plugin) Validate(cfg map[string]any) error {
	if s, _ := cfg["key"].(string); s == "" {
		return fmt.Errorf("key is required")
	}
	return nil
}

func (*plugin) Send(_ context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	key, _ := req.Config["key"].(string)
	v, ok := bot.StateGet(key)
	if !ok {
		return bot.SendResponse{StatusCode: 404, Body: "miss"}, nil
	}
	return bot.SendResponse{StatusCode: 200, Body: v}, nil
}

func (p *plugin) Receive(context.Context, bot.ReceiveRequest) ([]bot.InboundMessage, error) {
	if p.sent {
		return nil, nil
	}
	p.sent = true
	if err := bot.StateSet("shared", "token-42"); err != nil {
		return nil, err
	}
	return []bot.InboundMessage{{ChatID: "c1", Content: "hello"}}, nil
}

func main() {}
