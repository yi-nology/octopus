package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

type fakeWeChatMP struct {
	tokenCalls int
	sendBody   map[string]any
}

func newWeChatMPServer(t *testing.T, f *fakeWeChatMP, sendReply string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/token":
			f.tokenCalls++
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"TK","expires_in":7200}`))
		default:
			_ = json.NewDecoder(r.Body).Decode(&f.sendBody)
			_, _ = w.Write([]byte(sendReply))
		}
	}))
	orig := wechatMPAPIBase
	wechatMPAPIBase = srv.URL
	t.Cleanup(func() { wechatMPAPIBase = orig; srv.Close() })
}

func wechatMPReq() bot.SendRequest {
	return bot.SendRequest{
		Config: map[string]any{
			"app_id": "wx1", "app_secret": "sec", "template_id": "TPL1", "to_user": "openid-1",
		},
		Message: bot.Message{Content: "hello"},
	}
}

func TestWeChatMPSendTemplate(t *testing.T) {
	f := &fakeWeChatMP{}
	newWeChatMPServer(t, f, `{"errcode":0,"msgid":123}`)

	resp, err := (&wechatMP{}).Send(context.Background(), wechatMPReq())
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "openid-1", f.sendBody["touser"])
	require.Equal(t, "TPL1", f.sendBody["template_id"])
	data, _ := f.sendBody["data"].(map[string]any)
	require.Equal(t, "hello", data["content"].(map[string]any)["value"])

	// url 可选字段
	f2 := &fakeWeChatMP{}
	newWeChatMPServer(t, f2, `{"errcode":0}`)
	req := wechatMPReq()
	req.Config["url"] = "https://example.com/jump"
	_, err = (&wechatMP{}).Send(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "https://example.com/jump", f2.sendBody["url"])
}

func TestWeChatMPBizErrorFails(t *testing.T) {
	f := &fakeWeChatMP{}
	newWeChatMPServer(t, f, `{"errcode":43004,"errmsg":"require subscribe"}`)

	resp, err := (&wechatMP{}).Send(context.Background(), wechatMPReq())
	require.Error(t, err, "errcode!=0 must not be reported as success")
	require.Contains(t, err.Error(), "43004")
	require.Equal(t, 400, resp.StatusCode)
}
