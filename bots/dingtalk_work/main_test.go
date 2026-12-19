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

type fakeDingTalkWork struct {
	tokenCalls int
	sendBody   map[string]any
	sendQuery  string
}

func newFakeServer(t *testing.T, f *fakeDingTalkWork, sendReply string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gettoken":
			f.tokenCalls++
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"TK","expires_in":7200}`))
		default:
			f.sendQuery = r.URL.RawQuery
			_ = json.NewDecoder(r.Body).Decode(&f.sendBody)
			_, _ = w.Write([]byte(sendReply))
		}
	}))
	orig := dingtalkWorkAPIBase
	dingtalkWorkAPIBase = srv.URL
	t.Cleanup(func() { dingtalkWorkAPIBase = orig; srv.Close() })
	return srv
}

func workReq(cfg map[string]any) bot.SendRequest {
	base := map[string]any{"app_key": "k", "app_secret_dt": "s", "agent_id_dt": "123"}
	for k, v := range cfg {
		base[k] = v
	}
	return bot.SendRequest{Config: base, Message: bot.Message{Content: "hello"}}
}

func TestDingTalkWorkSendText(t *testing.T) {
	f := &fakeDingTalkWork{}
	newFakeServer(t, f, `{"errcode":0,"task_id":1}`)

	resp, err := (&dingtalkWork{}).Send(context.Background(), workReq(nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Contains(t, f.sendQuery, "access_token=TK")
	require.Equal(t, "123", f.sendBody["agent_id"])
	require.Equal(t, "@all", f.sendBody["userid_list"])
	msg, _ := f.sendBody["msg"].(map[string]any)
	require.Equal(t, "text", msg["msgtype"])
	require.Equal(t, "hello", msg["text"].(map[string]any)["content"])
	require.Equal(t, 1, f.tokenCalls)
}

func TestDingTalkWorkTokenCachedAcrossSends(t *testing.T) {
	f := &fakeDingTalkWork{}
	newFakeServer(t, f, `{"errcode":0}`)
	d := &dingtalkWork{}
	_, err := d.Send(context.Background(), workReq(nil))
	require.NoError(t, err)
	_, err = d.Send(context.Background(), workReq(nil))
	require.NoError(t, err)
	require.Equal(t, 1, f.tokenCalls, "second send must reuse cached token")
}

func TestDingTalkWorkDeptAndMarkdown(t *testing.T) {
	f := &fakeDingTalkWork{}
	newFakeServer(t, f, `{"errcode":0}`)

	_, err := (&dingtalkWork{}).Send(context.Background(),
		workReq(map[string]any{"dept_id": "42", "msg_type": "markdown"}))
	require.NoError(t, err)
	require.Equal(t, "42", f.sendBody["dept_id_list"])
	require.NotContains(t, f.sendBody, "userid_list", "dept mode replaces userid_list")
	msg, _ := f.sendBody["msg"].(map[string]any)
	require.Equal(t, "markdown", msg["msgtype"])
}

func TestDingTalkWorkBizErrorFails(t *testing.T) {
	f := &fakeDingTalkWork{}
	newFakeServer(t, f, `{"errcode":300001,"errmsg":"invalid agent"}`)

	resp, err := (&dingtalkWork{}).Send(context.Background(), workReq(nil))
	require.Error(t, err, "errcode!=0 must not be reported as success")
	require.Contains(t, err.Error(), "300001")
	require.Equal(t, 400, resp.StatusCode, "business rejection is terminal (non-retryable)")
}

func TestDingTalkWorkValidate(t *testing.T) {
	d := &dingtalkWork{}
	require.NoError(t, d.Validate(map[string]any{"app_key": "k", "app_secret_dt": "s", "agent_id_dt": "a"}))
	require.Error(t, d.Validate(map[string]any{"app_key": "k"}))
	require.Error(t, d.Validate(nil))
}
