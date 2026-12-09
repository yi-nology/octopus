package http

import (
	"bytes"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/modules/subscriber/adapter/mysql"
	subscriberapp "github.com/yi-nology/octopus-v2/internal/modules/subscriber/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

func newSubHandler(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	a := subscriberapp.New(mysql.NewPreferenceRepository(db), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1", AdminRoleIDs: []string{"1"}}))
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

func TestSubscriberUpsertAndList(t *testing.T) {
	h := newSubHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/subscribers",
		`{"channels":["01JC"],"sources":["prometheus"],"quiet_start_min":1320,"quiet_end_min":480}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"uid":"u1"`)

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/subscribers", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"total":1`)

	// 非法窗口 → 400
	resp = performJSON(t, h, "PATCH", "/api/v1/subscribers/u1",
		`{"channels":[],"quiet_start_min":9999,"quiet_end_min":0}`)
	require.Equal(t, 400, resp.Code)
}
