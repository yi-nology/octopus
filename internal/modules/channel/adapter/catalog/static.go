package catalog

import (
	"context"
	"fmt"

	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type Static struct{ items []botplugin.Manifest }

func NewStatic() *Static {
	return &Static{items: []botplugin.Manifest{
		{
			APIVersion: botplugin.APIV1, ABIVersion: 1, Name: "webhook",
			DisplayName: "Webhook", Version: "1.0.0", Description: "Generic JSON webhook",
			Capabilities: botplugin.Capabilities{Send: true, Network: []string{"public"}},
			Config: []botplugin.ConfigField{
				{Key: "url", Label: "URL", Type: "string", Required: true},
				{Key: "headers", Label: "Headers", Type: "json"},
				{Key: "secret", Label: "Secret", Type: "password"},
			},
			SecretFields: []string{"secret"},
		},
		{
			APIVersion: botplugin.APIV1, ABIVersion: 1, Name: "feishu_bot",
			DisplayName: "飞书群机器人", Version: "1.0.0", Description: "Feishu bot webhook",
			Capabilities: botplugin.Capabilities{Send: true, Network: []string{"public"}},
			Config: []botplugin.ConfigField{
				{Key: "webhook_url", Label: "Webhook URL", Type: "string", Required: true},
				{Key: "sign_secret", Label: "Sign Secret", Type: "password"},
			},
			SecretFields: []string{"sign_secret"},
		},
		{
			APIVersion: botplugin.APIV1, ABIVersion: 1, Name: "telegram",
			DisplayName: "Telegram Bot", Version: "1.0.0", Description: "Telegram sendMessage",
			Capabilities: botplugin.Capabilities{Send: true, Network: []string{"public"}},
			Config: []botplugin.ConfigField{
				{Key: "bot_token", Label: "Bot Token", Type: "password", Required: true},
				{Key: "chat_id", Label: "Chat ID", Type: "string", Required: true},
			},
			SecretFields: []string{"bot_token"},
		},
		{
			APIVersion: botplugin.APIV1, ABIVersion: 1, Name: "onebot",
			DisplayName: "OneBot v11（QQ）", Version: "1.0.0", Description: "OneBot v11 HTTP API",
			Capabilities: botplugin.Capabilities{Send: true, Network: []string{"public", "loopback"}},
			Config: []botplugin.ConfigField{
				{Key: "api_base", Label: "API Base", Type: "string", Required: true},
				{Key: "access_token", Label: "Access Token", Type: "password"},
				{Key: "target_type", Label: "Target Type", Type: "select", Options: []string{"group", "private"}, Default: "group"},
				{Key: "target_id", Label: "Target ID", Type: "string", Required: true},
			},
			SecretFields: []string{"access_token"},
		},
	}}
}

func (s *Static) List() []botplugin.Manifest { return s.items }

func (s *Static) Get(name string) (botplugin.Manifest, bool) {
	for _, m := range s.items {
		if m.Name == name {
			return m, true
		}
	}
	return botplugin.Manifest{}, false
}

func (s *Static) Validate(_ context.Context, name string, cfg map[string]any) error {
	m, ok := s.Get(name)
	if !ok {
		return fmt.Errorf("unknown bot %q", name)
	}
	return m.ValidateConfig(cfg)
}
