package http

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/modules/inbox/adapter/mysql"
	inboxapp "github.com/yi-nology/octopus/internal/modules/inbox/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/testkit"
)

type nopRenderer struct{}

func (nopRenderer) RenderByID(context.Context, string, string, map[string]any) (string, error) {
	return "digest", nil
}
func (nopRenderer) RenderText(_ context.Context, _ string, _ map[string]any) (string, error) {
	return "digest", nil
}

type nopDeliverer struct{}

func (nopDeliverer) QuickEnqueue(context.Context, string, string, string) error { return nil }

func newInboxHandler(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	a := inboxapp.New(mysql.NewItemRepository(db), mysql.NewDigestConfigRepository(db),
		nopRenderer{}, nopDeliverer{}, id.NewULID(), clock.System{})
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

func TestInboxReadAPIAndDigestCRUD(t *testing.T) {
	h := newInboxHandler(t)

	// 空收件箱
	resp := ut.PerformRequest(h.Engine, "GET", "/api/v1/inbox", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"unread_count":0`)

	resp = performJSON(t, h, "POST", "/api/v1/inbox/read", `{"all":true}`)
	require.Equal(t, 200, resp.Code)

	// digest CRUD
	resp = performJSON(t, h, "POST", "/api/v1/digests",
		`{"name":"daily","channel_id":"01JC","window_hours":24}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())

	// 重名校解 → 409
	resp = performJSON(t, h, "POST", "/api/v1/digests",
		`{"name":"daily","channel_id":"01JC","window_hours":24}`)
	require.Equal(t, 409, resp.Code, resp.Body.String())

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/digests", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"daily"`)

	resp = performJSON(t, h, "PATCH", "/api/v1/digests/x", `{"name":"n","channel_id":"c","window_hours":1}`)
	require.Equal(t, 404, resp.Code)
}

// PATCH 局部更新：只传 enabled 不得要求/覆盖 name/channel_id/window_hours。
func TestDigestPartialPatch(t *testing.T) {
	h := newInboxHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/digests",
		`{"name":"daily","channel_id":"01JC","template_id":"01JT","window_hours":24}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	resp = performJSON(t, h, "PATCH", "/api/v1/digests/"+created.Data.ID, `{"enabled":false}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"name":"daily"`)
	require.Contains(t, resp.Body.String(), `"channel_id":"01JC"`)
	require.Contains(t, resp.Body.String(), `"window_hours":24`)
	require.Contains(t, resp.Body.String(), `"enabled":false`)
}
