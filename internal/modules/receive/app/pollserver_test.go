package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

// newPollServer 模拟长轮询上游：有消息立即返回，否则等待 wait 毫秒后返回空。
func newPollServer(t *testing.T, msgs chan map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		waitMS, _ := strconv.Atoi(r.URL.Query().Get("wait"))
		if waitMS <= 0 || waitMS > 5000 {
			waitMS = 1000
		}
		select {
		case m := <-msgs:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []botplugin.InboundMessage{{
					ChatID:       asString(m["chat_id"]),
					FromID:       asString(m["from_id"]),
					FromName:     asString(m["from_name"]),
					Content:      asString(m["content"]),
					Raw:          asString(m["raw"]),
					ReceivedAtMS: time.Now().UnixMilli(),
				}},
			})
		case <-time.After(time.Duration(waitMS) * time.Millisecond):
			_, _ = w.Write([]byte(`{"messages":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
