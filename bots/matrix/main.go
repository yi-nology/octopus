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

type matrix struct{}

func (matrix) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "matrix",
		DisplayName: "Matrix", Version: "1.0.0", Description: "Matrix m.text via send/m.room.message",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "loopback"}},
		Config: []bot.ConfigField{
			{Key: "homeserver_url", Label: "Homeserver URL", Type: "string", Required: true},
			{Key: "access_token", Label: "Access Token", Type: "password", Required: true},
			{Key: "room_id", Label: "Room ID", Type: "string", Required: true},
		},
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

func init() { bot.Serve(matrix{}) }

func main() {}
