package main

import (
	"context"
	"fmt"
	"strings"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

type email struct{}

func (email) Manifest() bot.Manifest {
	return bot.Manifest{
		APIVersion: bot.APIV1, ABIVersion: 1, Name: "email",
		DisplayName: "邮件", Version: "1.0.0", Description: "SMTP 邮件（465 隐式 TLS / STARTTLS）",
		Capabilities: bot.Capabilities{Send: true, Network: []string{"public", "private"}},
		Config: []bot.ConfigField{
			{Key: "smtp_host", Label: "SMTP Host", Type: "string", Required: true},
			{Key: "smtp_port", Label: "SMTP Port", Type: "number", Default: int64(465)},
			{Key: "username", Label: "用户名", Type: "string", Required: true},
			{Key: "password", Label: "密码", Type: "password", Required: true},
			{Key: "from", Label: "发件人", Type: "string", Required: true},
			{Key: "recipients", Label: "收件人（逗号分隔）", Type: "string", Required: true},
			{Key: "subject", Label: "邮件主题", Type: "string", Default: "消息通知"},
		},
	}
}

func (email) Validate(cfg map[string]any) error {
	for _, k := range []string{"smtp_host", "username", "from", "recipients"} {
		if v, _ := cfg[k].(string); v == "" {
			return fmt.Errorf("%s is required", k)
		}
	}
	if p, ok := cfg["smtp_port"].(float64); ok && (p <= 0 || p > 65535) {
		return fmt.Errorf("smtp_port must be in (0,65535]")
	}
	return nil
}

func (email) Send(ctx context.Context, req bot.SendRequest) (bot.SendResponse, error) {
	host, _ := req.Config["smtp_host"].(string)
	port := 465
	if p, ok := req.Config["smtp_port"].(float64); ok && p > 0 {
		port = int(p)
	}
	username, _ := req.Config["username"].(string)
	password, _ := req.Config["password"].(string)
	from, _ := req.Config["from"].(string)
	recipientsRaw, _ := req.Config["recipients"].(string)
	subject := "消息通知"
	if s, _ := req.Config["subject"].(string); s != "" {
		subject = s
	}
	var to []string
	for _, r := range strings.Split(recipientsRaw, ",") {
		if r = strings.TrimSpace(r); r != "" {
			to = append(to, r)
		}
	}
	if len(to) == 0 {
		return bot.SendResponse{}, fmt.Errorf("no recipient configured (recipients field, comma separated)")
	}

	// markdown/html → HTML 邮件（与 v1 语义一致）
	html := req.Message.Format == "markdown" || req.Message.Format == "html"

	resp, err := bot.SMTPDo(bot.SMTPRequest{
		Host: host, Port: port, Username: username, Password: password,
		From: from, To: to, Subject: subject,
		Body: req.Message.Content, HTML: html,
		UseTLS: port == 465,
	})
	if err != nil {
		return bot.SendResponse{}, err
	}
	return bot.SendResponse{StatusCode: resp.Status, Body: resp.Body}, nil
}

func init() { bot.Serve(email{}) }

func main() {}
