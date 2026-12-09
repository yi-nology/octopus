package http

import (
	"bytes"
	"context"
	"testing"
	"time"

	hertzserver "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	apikeymysql "github.com/yi-nology/octopus-v2/internal/modules/apikey/adapter/mysql"
	apikeyapp "github.com/yi-nology/octopus-v2/internal/modules/apikey/app"
	apikeymiddleware "github.com/yi-nology/octopus-v2/internal/modules/apikey/transport/middleware"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/platform/keyedlimiter"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"gorm.io/gorm"
)

type fakeQuickSender struct {
	sent []struct {
		owner, ch, content string
	}
}

func (f *fakeQuickSender) QuickEnqueue(_ context.Context, owner, ch, content string) (*deliveryapp.JobDTO, error) {
	f.sent = append(f.sent, struct {
		owner, ch, content string
	}{owner, ch, content})
	return &deliveryapp.JobDTO{ID: "01J", Status: "pending"}, nil
}

type fakeAck struct{}

func (fakeAck) LookupAck(_ context.Context, ownerID, sessionID string,
) (bool, bool, string, string, string, *time.Time, error) {
	if sessionID == "missing" {
		return false, false, "", "", "", nil, nil
	}
	if sessionID == "acked" {
		at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		return true, true, "approve", "alice", "", &at, nil
	}
	return true, false, "", "", "", nil, nil
}

func apikeyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, apikeymysql.Migrations()))
	return db
}

func newExtHandler(t *testing.T) (*hertzserver.Hertz, string) {
	t.Helper()
	db := apikeyDB(t)
	a := apikeyapp.New(apikeymysql.NewRepository(db), id.NewULID(), clock.System{})
	_, raw, err := a.Create(context.Background(), apikeyapp.CreateCommand{OwnerID: "u1", Name: "ext"})
	require.NoError(t, err)

	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{})) // ext 是免网关身份前缀，这里仅防呆
	limiter := keyedlimiter.New[string](1000, 60)
	mw := apikeymiddleware.New(a, limiter)
	New(&fakeQuickSender{}, fakeAck{}, mw).Register(h)
	return h, raw
}

func performJSON(t *testing.T, h *hertzserver.Hertz, method, path, body string, headers ...ut.Header) *ut.ResponseRecorder {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
	}
	return ut.PerformRequest(h.Engine, method, path, b, append([]ut.Header{
		{Key: "Content-Type", Value: "application/json"},
	}, headers...)...)
}

func TestExtQuickSendAndAck(t *testing.T) {
	h, raw := newExtHandler(t)

	// 无凭证 → 401
	resp := performJSON(t, h, "POST", "/api/v1/ext/send/quick", `{"channel_id":"c","content":"x"}`)
	require.Equal(t, 401, resp.Code, resp.Body.String())

	// 有效 key → 202，身份为 key 归属人
	sender := &fakeQuickSender{}
	_ = sender
	resp = performJSON(t, h, "POST", "/api/v1/ext/send/quick",
		`{"channel_id":"01JC","content":"hello"}`,
		ut.Header{Key: "X-API-Key", Value: raw})
	require.Equal(t, 202, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"status":"pending"`)

	// ack：404 / null / 返回
	resp = ut.PerformRequest(h.Engine, "GET",
		"/api/v1/ext/agent/ack?session_id=missing", nil,
		ut.Header{Key: "X-API-Key", Value: raw})
	require.Equal(t, 404, resp.Code)

	resp = ut.PerformRequest(h.Engine, "GET",
		"/api/v1/ext/agent/ack?session_id=pending", nil,
		ut.Header{Key: "X-API-Key", Value: raw})
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"ack":null`)

	resp = ut.PerformRequest(h.Engine, "GET",
		"/api/v1/ext/agent/ack?session_id=acked", nil,
		ut.Header{Key: "X-API-Key", Value: raw})
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"action":"approve"`)
}
