package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

// fakeMatrixSync 模拟 homeserver：whoami + 两次 sync（首批只取游标，次批带各类事件）。
func newMatrixServer(t *testing.T, selfID string, syncBodies ...string) *httptest.Server {
	t.Helper()
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_matrix/client/v3/account/whoami":
			_, _ = w.Write([]byte(`{"user_id":"` + selfID + `"}`))
		case "/_matrix/client/v3/sync":
			call++
			i := call - 1
			if i >= len(syncBodies) {
				i = len(syncBodies) - 1
			}
			_, _ = w.Write([]byte(syncBodies[i]))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func matrixReceive(t *testing.T, m *matrix, cfg map[string]any) []bot.InboundMessage {
	t.Helper()
	msgs, err := m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.NoError(t, err)
	return msgs
}

func TestMatrixReceiveCursorAndFilter(t *testing.T) {
	syncBodies := []string{
		// 首批：只要游标，不回放历史
		`{"next_batch":"s1","rooms":{"join":{"!r1:x":{"timeline":{"events":[
			{"type":"m.room.message","sender":"@old:x","event_id":"$old","origin_server_ts":1,
			 "content":{"msgtype":"m.text","body":"history"}}]}}}}}`,
		// 次批：全类事件
		`{"next_batch":"s2","rooms":{"join":{
			"!r1:x":{"timeline":{"events":[
				{"type":"m.room.message","sender":"@self:x","event_id":"$self","origin_server_ts":10,
				 "content":{"msgtype":"m.text","body":"my own"}},
				{"type":"m.room.message","sender":"@alice:x","event_id":"$img","origin_server_ts":11,
				 "content":{"msgtype":"m.image","body":"pic"}},
				{"type":"m.room.message","sender":"@alice:x","event_id":"$empty","origin_server_ts":12,
				 "content":{"msgtype":"m.text","body":"  "}},
				{"type":"m.room.message","sender":"","event_id":"$nosender","origin_server_ts":13,
				 "content":{"msgtype":"m.text","body":"x"}},
				{"type":"m.room.message","sender":"@alice:x","event_id":"$ok","origin_server_ts":14,
				 "content":{"msgtype":"m.text","body":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V"}},
				{"type":"m.room.message","sender":"@bob:x","event_id":"$notice","origin_server_ts":15,
				 "content":{"msgtype":"m.notice","body":"notice body"}},
				{"type":"m.reaction","sender":"@alice:x","event_id":"$react","origin_server_ts":16,
				 "content":{"m.relates_to":{"event_id":"$ok"}}}
			]}},
			"!r2:x":{"timeline":{"events":[
				{"type":"m.room.message","sender":"@alice:x","event_id":"$otherroom","origin_server_ts":17,
				 "content":{"msgtype":"m.text","body":"wrong room"}}
			]}}
		}}}`,
		// 第三批：空
		`{"next_batch":"s3","rooms":{"join":{}}}`,
	}
	srv := newMatrixServer(t, "@self:x", syncBodies...)
	m := &matrix{}
	cfg := map[string]any{"homeserver_url": srv.URL, "access_token": "T", "room_id": "!r1:x"}

	// 首次：只取游标，不回放
	require.Empty(t, matrixReceive(t, m, cfg))
	require.Equal(t, "s1", m.since)
	require.Equal(t, "@self:x", m.selfID)

	// 次批：只放行 room r1 内的人类 text/notice 消息
	msgs := matrixReceive(t, m, cfg)
	require.Len(t, msgs, 2)
	require.Equal(t, "@alice:x", msgs[0].FromID)
	require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", msgs[0].Content)
	require.Equal(t, "$ok", msgs[0].Raw)
	require.Equal(t, "@bob:x", msgs[1].FromID, "m.notice is accepted")
	require.Equal(t, "s2", m.since)

	// 第三批：无新消息但游标推进
	require.Empty(t, matrixReceive(t, m, cfg))
	require.Equal(t, "s3", m.since)
}

func TestMatrixReceiveSyncErrorKeepsCursor(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_matrix/client/v3/account/whoami":
			_, _ = w.Write([]byte(`{"user_id":"@self:x"}`))
		case "/_matrix/client/v3/sync":
			calls++
			if calls == 1 {
				_, _ = w.Write([]byte(`{"next_batch":"s1","rooms":{"join":{}}}`))
				return
			}
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"errcode":"M_UNKNOWN"}`))
		}
	}))
	defer srv.Close()

	m := &matrix{}
	cfg := map[string]any{"homeserver_url": srv.URL, "access_token": "T", "room_id": "!r1:x"}
	require.Empty(t, matrixReceive(t, m, cfg))
	require.Equal(t, "s1", m.since)

	_, err := m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 100})
	require.Error(t, err, "sync 500 must surface as error")
	require.Equal(t, "s1", m.since, "cursor must NOT advance on error — no message skipping")
}

func TestMatrixReceiveWhoamiError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"errcode":"M_UNKNOWN_TOKEN"}`))
	}))
	defer srv.Close()

	m := &matrix{}
	_, err := m.Receive(context.Background(), bot.ReceiveRequest{
		Config:    map[string]any{"homeserver_url": srv.URL, "access_token": "bad", "room_id": "!r1:x"},
		TimeoutMS: 100,
	})
	require.Error(t, err)
	require.Empty(t, m.selfID, "failed whoami must not be cached")
}
