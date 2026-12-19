package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func TestMattermostSend(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"id":"p1"}`))
	}))
	defer srv.Close()

	// 带尾斜杠的 server_url 也要拼对
	resp, err := (mattermost{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"server_url": srv.URL + "/", "access_token": "T", "channel_id": "C1"},
		Message: bot.Message{Content: "hello"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "/api/v4/posts", gotPath)
	require.Equal(t, "Bearer T", gotAuth)
	require.Equal(t, "C1", body["channel_id"])
	require.Equal(t, "hello", body["message"])

	require.NoError(t, (mattermost{}).Validate(map[string]any{"server_url": "u", "access_token": "t", "channel_id": "c"}))
	require.Error(t, (mattermost{}).Validate(nil))
}

func TestMattermostSendUpstreamErrorPassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
	}))
	defer srv.Close()
	resp, err := (mattermost{}).Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"server_url": srv.URL, "access_token": "T", "channel_id": "C1"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode, "engine judges by status")
}

func TestMattermostReceiveCursorFilterAndNameCache(t *testing.T) {
	var sinceQueries []string
	userCalls := 0
	now := time.Now().UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v4/users/me":
			_, _ = w.Write([]byte(`{"id":"me1"}`))
		case strings.HasPrefix(r.URL.Path, "/api/v4/users/"):
			userCalls++
			_, _ = w.Write([]byte(`{"id":"u2","username":"alice","first_name":"Alice","last_name":"A"}`))
		case strings.HasSuffix(r.URL.Path, "/posts"):
			sinceQueries = append(sinceQueries, r.URL.Query().Get("since"))
			if len(sinceQueries) == 1 {
				// 次批：全类事件（首批只取游标，不发 posts 请求）
				_, _ = w.Write([]byte(`{"order":["p1","p2","p3","p4","p5"],"posts":{
					"p1":{"id":"p1","create_at":` + itoa(now+60000) + `,"user_id":"me1","message":"self echo","channel_id":"C1"},
					"p2":{"id":"p2","create_at":` + itoa(now+50000) + `,"user_id":"u2","message":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V","channel_id":"C1"},
					"p3":{"id":"p3","create_at":` + itoa(now+50000) + `,"user_id":"u2","message":"second same user","channel_id":"C1"},
					"p4":{"id":"p4","create_at":` + itoa(now+40000) + `,"user_id":"u3","message":"  ","channel_id":"C1"},
					"p5":{"id":"p5","create_at":` + itoa(now+30000) + `,"user_id":"u3","message":"system join","type":"system_join_channel","channel_id":"C1"}
				}}`))
				return
			}
			_, _ = w.Write([]byte(`{"order":[],"posts":{}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	mm := &mattermost{}
	cfg := map[string]any{"server_url": srv.URL, "access_token": "T", "channel_id": "C1"}
	recv := func() []bot.InboundMessage {
		t.Helper()
		msgs, err := mm.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
		require.NoError(t, err)
		return msgs
	}

	// 首次：users/me + since=now，不发 posts，不回放
	require.Empty(t, recv())
	require.Equal(t, "me1", mm.selfID)
	require.Empty(t, sinceQueries, "initial receive must not fetch posts")

	// 次批：放行 p2/p3（同用户）、滤掉 self/空/系统贴
	msgs := recv()
	require.Len(t, msgs, 2)
	require.Equal(t, "u2", msgs[0].FromID)
	require.Equal(t, "Alice A", msgs[0].FromName, "display name from users API")
	require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", msgs[0].Content)
	require.Equal(t, "second same user", msgs[1].Content)
	require.Equal(t, 1, userCalls, "user name must be cached")
	require.Equal(t, now+60000, mm.since, "cursor advances to max create_at (incl. filtered posts)")
	require.Len(t, sinceQueries, 1)

	// 第三批：空，但游标继续透传
	require.Empty(t, recv())
	require.Len(t, sinceQueries, 2)
}

func TestMattermostReceiveAPIErrorKeepsCursor(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/users/me":
			_, _ = w.Write([]byte(`{"id":"me1"}`))
		default:
			calls++
			if calls == 1 {
				w.WriteHeader(200)
				_, _ = w.Write([]byte(`{"order":[],"posts":{}}`))
				return
			}
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
		}
	}))
	defer srv.Close()

	mm := &mattermost{}
	cfg := map[string]any{"server_url": srv.URL, "access_token": "T", "channel_id": "C1"}
	_, err := mm.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	sinceAfterInit := mm.since

	_, err = mm.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err, "first posts fetch (empty) succeeds")
	_, err = mm.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.Error(t, err, "posts 500 must surface")
	require.Equal(t, sinceAfterInit, mm.since, "cursor unchanged on error")
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
