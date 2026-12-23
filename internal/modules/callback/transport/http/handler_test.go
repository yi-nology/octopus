package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

	// 更新（局部字段：省略 on_failure 必须保留创建时的 true）
	resp = patch(t, h, "/api/v1/webhooks/"+created.Data.Webhook.ID,
		`{"url":"https://ci.example.com/hook2","on_success":true,"enabled":true}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "hook2")
	require.Contains(t, resp.Body.String(), `"on_failure":true`)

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

func TestWebhookTestEndpointSendsSignedEvent(t *testing.T) {
	var gotBody map[string]any
	var gotEvent, gotSig string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		gotEvent = r.Header.Get("X-Octopus-Event")
		gotSig = r.Header.Get("X-Octopus-Signature")
		w.WriteHeader(200)
	}))
	defer upstream.Close()

	h := newH(t)
	resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/webhooks",
		&ut.Body{Body: bytes.NewBufferString(`{"url":"` + upstream.URL + `","secret":"s3","allow_loopback":true,"on_success":true,"on_failure":true}`),
			Len: len(`{"url":"` + upstream.URL + `","secret":"s3","allow_loopback":true,"on_success":true,"on_failure":true}`)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			Webhook struct {
				ID string `json:"id"`
			} `json:"webhook"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	resp = ut.PerformRequest(h.Engine, "POST", "/api/v1/webhooks/"+created.Data.Webhook.ID+"/test", nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	var out struct {
		Data struct {
			UpstreamStatus int  `json:"upstream_status"`
			OK             bool `json:"ok"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
	require.True(t, out.Data.OK)
	require.Equal(t, 200, out.Data.UpstreamStatus)
	require.Equal(t, "send.test", gotEvent)
	require.NotEmpty(t, gotSig, "signature header must be present")
	require.NotEmpty(t, gotBody, "test payload must be delivered")

	// 不存在的 webhook → 404
	resp = ut.PerformRequest(h.Engine, "POST", "/api/v1/webhooks/01NOPE/test", nil)
	require.Equal(t, 404, resp.Code)
}

func TestWebhookTestEndpointUpstream4xxIsResultNotError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(405)
	}))
	defer upstream.Close()

	h := newH(t)
	body := `{"url":"` + upstream.URL + `","allow_loopback":true,"on_success":true}`
	resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/webhooks",
		&ut.Body{Body: bytes.NewBufferString(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	require.Equal(t, 201, resp.Code)
	var created struct {
		Data struct {
			Webhook struct {
				ID string `json:"id"`
			} `json:"webhook"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	resp = ut.PerformRequest(h.Engine, "POST", "/api/v1/webhooks/"+created.Data.Webhook.ID+"/test", nil)
	require.Equal(t, 200, resp.Code, "upstream 4xx is a probe result, not a platform error: %s", resp.Body.String())
	var out struct {
		Data struct {
			UpstreamStatus int  `json:"upstream_status"`
			OK             bool `json:"ok"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
	require.Equal(t, 405, out.Data.UpstreamStatus)
	require.False(t, out.Data.OK)
}
