package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus-v2/sdk/go/botplugin"
)

func matrixTestServer(t *testing.T) (*httptest.Server, *[]url.Values) {
	t.Helper()
	var mu sync.Mutex
	var syncQueries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_matrix/client/v3/account/whoami":
			_, _ = w.Write([]byte(`{"user_id":"@bot:test"}`))
		case "/_matrix/client/v3/sync":
			q := r.URL.Query()
			mu.Lock()
			syncQueries = append(syncQueries, q)
			mu.Unlock()
			if q.Get("since") == "" {
				_, _ = w.Write([]byte(`{"next_batch":"s1","rooms":{"join":{"!room:test":{"timeline":{"events":[
					{"type":"m.room.message","sender":"@alice:test","event_id":"$old","origin_server_ts":1,"content":{"msgtype":"m.text","body":"old backlog"}}
				]}}}}}`))
				return
			}
			if q.Get("since") == "s2" {
				_, _ = w.Write([]byte(`{"next_batch":"s3","rooms":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"next_batch":"s2","rooms":{"join":{
				"!room:test":{"timeline":{"events":[
					{"type":"m.room.message","sender":"@bot:test","event_id":"$self","origin_server_ts":2,"content":{"msgtype":"m.text","body":"self echo"}},
					{"type":"m.room.message","sender":"@alice:test","event_id":"$a1","origin_server_ts":3,"content":{"msgtype":"m.text","body":"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V"}},
					{"type":"m.room.message","sender":"@alice:test","event_id":"$img","origin_server_ts":4,"content":{"msgtype":"m.image","body":"pic.png"}}
				]}},
				"!other:test":{"timeline":{"events":[
					{"type":"m.room.message","sender":"@bob:test","event_id":"$b1","origin_server_ts":5,"content":{"msgtype":"m.text","body":"other room"}}
				]}}
			}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &syncQueries
}

func TestMatrixReceiveInitialSyncSkipsBacklog(t *testing.T) {
	srv, queries := matrixTestServer(t)
	m := &matrix{}
	cfg := map[string]any{
		"homeserver_url": srv.URL, "access_token": "tok", "room_id": "!room:test",
	}

	msgs, err := m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 50})
	require.NoError(t, err)
	require.Empty(t, msgs, "initial sync must not deliver backlog")
	require.Equal(t, "s1", m.since)
	require.Equal(t, 1, len(*queries))
	require.Empty(t, (*queries)[0].Get("since"))
}

func TestMatrixReceiveFiltersRoomSelfAndNonText(t *testing.T) {
	srv, queries := matrixTestServer(t)
	m := &matrix{since: "s1", selfID: "@bot:test"}
	cfg := map[string]any{
		"homeserver_url": srv.URL, "access_token": "tok", "room_id": "!room:test",
	}

	msgs, err := m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 50})
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	require.Equal(t, "!room:test", msgs[0].ChatID)
	require.Equal(t, "@alice:test", msgs[0].FromID)
	require.Equal(t, "ok 01JG8Z3W5V7Q8M9N0P1R2S3T4V", msgs[0].Content)
	require.Equal(t, int64(3), msgs[0].ReceivedAtMS)
	require.Equal(t, "s2", m.since)

	msgs, err = m.Receive(context.Background(), bot.ReceiveRequest{Config: cfg, TimeoutMS: 50})
	require.NoError(t, err)
	require.Empty(t, msgs)
	require.Equal(t, "s2", (*queries)[len(*queries)-1].Get("since"))
}

func TestMatrixReceiveSyncError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_matrix/client/v3/account/whoami" {
			_, _ = w.Write([]byte(`{"user_id":"@bot:test"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errcode":"M_UNKNOWN_TOKEN"}`))
	}))
	defer srv.Close()

	_, err := (&matrix{}).Receive(context.Background(), bot.ReceiveRequest{
		Config: map[string]any{
			"homeserver_url": srv.URL, "access_token": "bad", "room_id": "!room:test",
		},
		TimeoutMS: 50,
	})
	require.ErrorContains(t, err, "M_UNKNOWN_TOKEN")
}
