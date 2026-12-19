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

type fakeWeChatApp struct {
	tokenCalls int
	sendBody   map[string]any
	sendQuery  string
}

func newWeChatAppServer(t *testing.T, f *fakeWeChatApp, sendReply string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			f.tokenCalls++
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"TK","expires_in":7200}`))
		default:
			f.sendQuery = r.URL.RawQuery
			_ = json.NewDecoder(r.Body).Decode(&f.sendBody)
			_, _ = w.Write([]byte(sendReply))
		}
	}))
	orig := wechatAppAPIBase
	wechatAppAPIBase = srv.URL
	t.Cleanup(func() { wechatAppAPIBase = orig; srv.Close() })
}

func wechatAppReq(cfg map[string]any) bot.SendRequest {
	base := map[string]any{"corp_id": "corp", "secret": "sec", "agent_id": "1000002"}
	for k, v := range cfg {
		base[k] = v
	}
	return bot.SendRequest{Config: base, Message: bot.Message{Content: "hello"}}
}

func TestWeChatAppSendText(t *testing.T) {
	f := &fakeWeChatApp{}
	newWeChatAppServer(t, f, `{"errcode":0,"errmsg":"ok"}`)
	w := &wechatApp{}

	resp, err := w.Send(context.Background(), wechatAppReq(nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Contains(t, f.sendQuery, "access_token=TK")
	require.Equal(t, "@all", f.sendBody["touser"])
	require.Equal(t, "1000002", f.sendBody["agentid"])
	require.Equal(t, "text", f.sendBody["msgtype"])
	require.Equal(t, "hello", f.sendBody["text"].(map[string]any)["content"])

	// token 缓存复用（同一实例）
	_, err = w.Send(context.Background(), wechatAppReq(nil))
	require.NoError(t, err)
	_, err = w.Send(context.Background(), wechatAppReq(nil))
	require.NoError(t, err)
	require.Equal(t, 1, f.tokenCalls)
}

func TestWeChatAppBizErrorFails(t *testing.T) {
	f := &fakeWeChatApp{}
	newWeChatAppServer(t, f, `{"errcode":82001,"errmsg":"all touser invalid"}`)

	resp, err := (&wechatApp{}).Send(context.Background(), wechatAppReq(nil))
	require.Error(t, err, "errcode!=0 must not be reported as success")
	require.Contains(t, err.Error(), "82001")
	require.Equal(t, 400, resp.StatusCode, "business rejection is terminal")
}

func TestWeChatAppTokenErrorFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":40013,"errmsg":"invalid corpid"}`))
	}))
	orig := wechatAppAPIBase
	wechatAppAPIBase = srv.URL
	t.Cleanup(func() { wechatAppAPIBase = orig; srv.Close() })

	_, err := (&wechatApp{}).Send(context.Background(), wechatAppReq(nil))
	require.Error(t, err)
	require.Contains(t, err.Error(), "40013")
}
