package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/testkit"
	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

func TestEmailSendThroughSMTP(t *testing.T) {
	srv := testkit.NewSMTPServer(t)

	resp, err := email{}.Send(testContext(), bot.SendRequest{
		Config: map[string]any{
			"smtp_host":  "127.0.0.1",
			"smtp_port":  float64(srv.Port()),
			"username":   "user",
			"password":   "pass",
			"from":       "octopus@example.com",
			"recipients": "a@example.com, b@example.com",
			"subject":    "部署通知",
		},
		Message: bot.Message{Content: "build passed", Format: "text"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, 1, srv.Len())

	raw := srv.Messages[0]
	require.Contains(t, raw, "From: octopus@example.com")
	require.Contains(t, raw, "To: a@example.com,b@example.com")
	require.Contains(t, raw, "Subject: 部署通知")
	require.Contains(t, raw, "text/plain")
	require.Contains(t, raw, "build passed")
}

func TestEmailHTMLFormat(t *testing.T) {
	srv := testkit.NewSMTPServer(t)
	resp, err := email{}.Send(testContext(), bot.SendRequest{
		Config: map[string]any{
			"smtp_host":  "127.0.0.1",
			"smtp_port":  float64(srv.Port()),
			"username":   "user",
			"password":   "pass",
			"from":       "octopus@example.com",
			"recipients": "a@example.com",
		},
		Message: bot.Message{Content: "<b>done</b>", Format: "markdown"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Contains(t, srv.Messages[0], "text/html")
	require.Contains(t, srv.Messages[0], "<b>done</b>")
}

func TestEmailValidateAndEmptyRecipients(t *testing.T) {
	require.NoError(t, email{}.Validate(map[string]any{
		"smtp_host": "h", "username": "u", "from": "f", "recipients": "a@x",
	}))
	require.Error(t, email{}.Validate(nil))

	_, err := email{}.Send(testContext(), bot.SendRequest{
		Config: map[string]any{
			"smtp_host":  "127.0.0.1",
			"smtp_port":  float64(testkit.NewSMTPServer(t).Port()),
			"username":   "u",
			"password":   "p",
			"from":       "f",
			"recipients": " , ",
		},
		Message: bot.Message{Content: "x"},
	})
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "recipient"))
}
