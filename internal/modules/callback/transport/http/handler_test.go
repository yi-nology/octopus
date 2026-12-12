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
	callbackmysql "github.com/yi-nology/octopus/internal/modules/callback/adapter/mysql"
	callbackapp "github.com/yi-nology/octopus/internal/modules/callback/app"
	"github.com/yi-nology/octopus/internal/modules/channel/adapter/secretx"
	channelport "github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/testkit"
)

type stubChannels struct{}

func (stubChannels) GetSnapshot(_ context.Context, _, _ string) (*channelport.Snapshot, error) {
	return nil, nil
}
func (stubChannels) GetSnapshotByID(_ context.Context, _ uint64) (*channelport.Snapshot, error) {
	return nil, nil
}

func newH(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, callbackmysql.Migrations()))
	cipher, err := secretx.NewCipher("cb-test-key", nil)
	require.NoError(t, err)
	a := callbackapp.New(callbackmysql.NewRepository(db), cipher, stubChannels{}, id.NewULID(), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1", AdminRoleIDs: []string{"1"}}))
	New(a).Register(h)
	return h
}

func patch(t *testing.T, h *server.Hertz, path, body string) *ut.ResponseRecorder {
	t.Helper()
	return ut.PerformRequest(h.Engine, "PATCH", path,
		&ut.Body{Body: bytes.NewBufferString(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
}

func TestWebhookCRUDOverHTTP(t *testing.T) {
	h := newH(t)

	createBody := `{"url":"https://ci.example.com/hook","on_success":true,"on_failure":true}`
	resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/webhooks",
		&ut.Body{Body: bytes.NewBufferString(createBody), Len: len(createBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			Webhook struct {
				ID string `json:"id"`
			} `json:"webhook"`
			Secret string `json:"secret"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.Webhook.ID)
	require.Contains(t, created.Data.Secret, "whsec_")

	// 列表不回明文密钥
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/webhooks", nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.NotContains(t, resp.Body.String(), created.Data.Secret)

	// 更新
	resp = patch(t, h, "/api/v1/webhooks/"+created.Data.Webhook.ID,
		`{"url":"https://ci.example.com/hook2","on_success":true,"enabled":true}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "hook2")

	// 不存在 → 404 包络
	resp = patch(t, h, "/api/v1/webhooks/01MISSING",
		`{"url":"https://x","on_success":true,"enabled":true}`)
	require.Equal(t, 404, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"code":"not_found"`)

	// 删除 → 列表归零
	resp = ut.PerformRequest(h.Engine, "DELETE", "/api/v1/webhooks/"+created.Data.Webhook.ID, nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/webhooks", nil)
	require.Contains(t, resp.Body.String(), `"total":0`)
}
