package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

func TestMattermostReceivePollAndFilter(t *testing.T) {
	var mu sync.Mutex
	var postQueries []string
	postCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v4/users/me":
			_, _ = w.Write([]byte(`{"id":"bot1","username":"octobot"}`))
		case r.URL.Path == "/api/v4/users/u-alice":
			_, _ = w.Write([]byte(`{"id":"u-alice","username":"alice","first_name":"Alice"}`))
		case strings.HasPrefix(r.URL.Path, "/api/v4/channels/chan1/posts"):
			since := r.URL.Query().Get("since")
			mu.Lock()
			postCalls++
			postQueries = append(postQueries, since)
			mu.Unlock()
			s, _ := strconv.ParseInt(since, 10, 64)
			_, _ = fmt.Fprintf(w, `{"order":["p1","p2","p3","p4"],"posts":{
				"p1":{"id":"p1","create_at":%d,"user_id":"u-alice","message":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V","channel_id":"chan1"},
				"p2":{"id":"p2","create_at":%d,"user_id":"bot1","message":"echo","channel_id":"chan1"},
				"p3":{"id":"p3","create_at":%d,"user_id":"u-alice","message":"","channel_id":"chan1"},
				"p4":{"id":"p4","create_at":%d,"user_id":"u-alice","message":"joined","type":"system_join_leave","channel_id":"chan1"}
			}}`, s+100, s+200, s+300, s+400)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	m := &mattermost{}
	cfg := map[string]any{"server_url": srv.URL, "access_token": "tok", "channel_id": "chan1"}

	// 首个 poll 只初始化游标（当前时刻），不回放历史
	msgs, err := m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Empty(t, msgs)
	require.True(t, m.initial)
	require.Positive(t, m.since)
	require.Equal(t, 0, postCalls, "initial poll must not read channel posts")

	// 第二次：只放行 alice 的文本，机器人/空消息/系统消息被过滤，游标推进到最大 create_at
	msgs, err = m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	require.Equal(t, "chan1", msgs[0].ChatID)
	require.Equal(t, "u-alice", msgs[0].FromID)
	require.Equal(t, "Alice", msgs[0].FromName)
	require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", msgs[0].Content)

	mu.Lock()
	firstSince := postQueries[0]
	mu.Unlock()
	s, _ := strconv.ParseInt(firstSince, 10, 64)
	require.Equal(t, s+400, m.since)

	// 第三次：游标透传到查询参数
	_, err = m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	mu.Lock()
	last := postQueries[len(postQueries)-1]
	mu.Unlock()
	require.Equal(t, strconv.FormatInt(s+400, 10), last)
}

func TestMattermostReceivePostsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v4/users/me" {
			_, _ = w.Write([]byte(`{"id":"bot1"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
	}))
	defer srv.Close()

	m := &mattermost{initial: true, since: 1}
	_, err := m.Receive(context.Background(), bot.ReceiveRequest{
		Config: map[string]any{
			"server_url": srv.URL, "access_token": "tok", "channel_id": "chan1",
		},
		TimeoutMS: 100,
	})
	require.ErrorContains(t, err, "forbidden")
}
