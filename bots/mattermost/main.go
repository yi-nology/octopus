package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type mattermost struct{}

func (mattermost) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "mattermost",
		DisplayName: "Mattermost", Version: "1.0.0", Description: "Mattermost REST API /api/v4/posts",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public"}},
		Config: []bot.ConfigField{
			{Key: "server_url", Label: "Server URL", Type: "string", Required: true},
			{Key: "access_token", Label: "Access Token", Type: "password", Required: true},
			{Key: "channel_id", Label: "Channel ID", Type: "string", Required: true},
		},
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
		Body: body,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: string(resp.Body)}, nil
}

func init() { bot.Serve(mattermost{}) }

func main() {}
