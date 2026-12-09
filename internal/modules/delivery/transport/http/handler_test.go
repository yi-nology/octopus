package http

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	channelport "github.com/yi-nology/octopus-v2/internal/modules/channel/port"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/notifier"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

type fakeChannels struct{}

func (fakeChannels) GetSnapshot(context.Context, string, string) (*channelport.Snapshot, error) {
	return &channelport.Snapshot{ID: 1, PublicID: "01JC", OwnerID: "u1", Type: "webhook", Status: "enabled",
		Config: map[string]any{"url": "https://x"}}, nil
}
func (fakeChannels) GetSnapshotByID(context.Context, uint64) (*channelport.Snapshot, error) {
	return fakeChannels{}.GetSnapshot(context.Background(), "", "")
}

type fakeTemplates struct{}

func (fakeTemplates) RenderByID(context.Context, string, string, map[string]any) (string, error) {
	return "hello", nil
}
func (fakeTemplates) RenderText(_ context.Context, content string, _ map[string]any) (string, error) {
	return content, nil
}

func newTestHandler(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	repo := mysql.NewRepository(db)
	n := notifier.NewNoop()
	a := deliveryapp.New(repo, repo, fakeChannels{}, fakeTemplates{}, n, id.NewULID(), clock.System{},
		domain.RetryPolicy{MaxAttempts: 3, Base: time.Second, Max: time.Minute})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1"}))
	New(a).Register(h)
	return h
}

func performJSON(t *testing.T, h *server.Hertz, method, path, body string) *ut.ResponseRecorder {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
	}
	return ut.PerformRequest(h.Engine, method, path, b, ut.Header{Key: "Content-Type", Value: "application/json"})
}

func TestEnqueueAndGet(t *testing.T) {
	h := newTestHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/sends",
		`{"channel_id":"01JC","template_id":"01JT","variables":{"name":"x"},"idempotency_key":"k1"}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)
	require.Equal(t, "pending", created.Data.Status)

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/sends/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"attempts":[]`)
}

func TestEnqueueIdempotentReplay(t *testing.T) {
	h := newTestHandler(t)
	body := `{"channel_id":"01JC","template_id":"01JT","variables":{},"idempotency_key":"same"}`
	resp1 := performJSON(t, h, "POST", "/api/v1/sends", body)
	resp2 := performJSON(t, h, "POST", "/api/v1/sends", body)
	require.Equal(t, 202, resp1.Code, resp1.Body.String())
	require.Equal(t, 202, resp2.Code, resp2.Body.String())
	require.Contains(t, resp1.Body.String(), `"status":"pending"`)
	require.Contains(t, resp2.Body.String(), `"status":"pending"`)
}

func TestQuickSend(t *testing.T) {
	h := newTestHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/sends/quick",
		`{"channel_id":"01JC","content":"raw content"}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"status":"pending"`)
}

func TestListJobs(t *testing.T) {
	h := newTestHandler(t)
	performJSON(t, h, "POST", "/api/v1/sends/quick", `{"channel_id":"01JC","content":"one"}`)
	performJSON(t, h, "POST", "/api/v1/sends/quick", `{"channel_id":"01JC","content":"two"}`)
	resp := ut.PerformRequest(h.Engine, "GET", "/api/v1/sends?status=pending&page=1&page_size=10", nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"total":2`)
}
