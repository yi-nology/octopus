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

type fakeQQ struct {
	tokenBody   map[string]any
	sendPaths   []string
	sendBody    map[string]any
	sendHeaders http.Header
}

func newQQServer(t *testing.T, f *fakeQQ, sendReply string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/getAppAccessToken" {
			_ = json.NewDecoder(r.Body).Decode(&f.tokenBody)
			_, _ = w.Write([]byte(`{"access_token":"TK","expires_in":7200}`))
			return
		}
		f.sendPaths = append(f.sendPaths, r.URL.Path)
		f.sendHeaders = r.Header
		_ = json.NewDecoder(r.Body).Decode(&f.sendBody)
		_, _ = w.Write([]byte(sendReply))
	}))
	origToken, origAPI := qqTokenBase, qqAPIBase
	qqTokenBase, qqAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { qqTokenBase, qqAPIBase = origToken, origAPI; srv.Close() })
}

func qqReq(targetType string) bot.SendRequest {
	return bot.SendRequest{
		Config: map[string]any{
			"app_id": "102", "app_secret": "sec",
			"target_type": targetType, "target_id": "T1",
		},
		Message: bot.Message{Content: "hello"},
	}
}

func TestQQChannelSend(t *testing.T) {
	f := &fakeQQ{}
	newQQServer(t, f, `{"id":"m1"}`)

	resp, err := (qqOfficial{}).Send(context.Background(), qqReq("channel"))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "102", f.tokenBody["appId"])
	require.Equal(t, []string{"/channels/T1/messages"}, f.sendPaths)
	require.Equal(t, "QQBot TK", f.sendHeaders.Get("Authorization"))
	require.Equal(t, "102", f.sendHeaders.Get("X-Union-Appid"), "channel mode requires X-Union-Appid")
	require.Equal(t, "hello", f.sendBody["content"])
	require.Equal(t, float64(0), f.sendBody["msg_type"])
}

func TestQQGroupAndC2CUseMsgSeq(t *testing.T) {
	f := &fakeQQ{}
	newQQServer(t, f, `{"id":"m1"}`)

	_, err := (qqOfficial{}).Send(context.Background(), qqReq("group"))
	require.NoError(t, err)
	require.Equal(t, []string{"/v2/groups/T1/messages"}, f.sendPaths)
	seq1, ok := f.sendBody["msg_seq"].(float64)
	require.True(t, ok, "group sends must carry msg_seq")

	_, err = (qqOfficial{}).Send(context.Background(), qqReq("c2c"))
	require.NoError(t, err)
	require.Equal(t, []string{"/v2/groups/T1/messages", "/v2/users/T1/messages"}, f.sendPaths)
	seq2 := f.sendBody["msg_seq"].(float64)
	require.Greater(t, seq2, seq1, "msg_seq must increase across sends")
}

func TestQQTokenMissingFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// HTTP 200 但无 access_token（QQ 侧错误体形态）——绝不能当成功
		_, _ = w.Write([]byte(`{"code":11244,"message":"invalid appid"}`))
	}))
	origToken := qqTokenBase
	qqTokenBase = srv.URL
	t.Cleanup(func() { qqTokenBase = origToken; srv.Close() })

	_, err := (qqOfficial{}).Send(context.Background(), qqReq("channel"))
	require.Error(t, err, "missing access_token must not be reported as success")
	require.Contains(t, err.Error(), "access token")
}
