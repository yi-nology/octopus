package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	agentmysql "github.com/yi-nology/octopus-v2/internal/modules/agent/adapter/mysql"
	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	apikeymysql "github.com/yi-nology/octopus-v2/internal/modules/apikey/adapter/mysql"
	apikeyapp "github.com/yi-nology/octopus-v2/internal/modules/apikey/app"
	apikeyhttp "github.com/yi-nology/octopus-v2/internal/modules/apikey/transport/http"
	apikeymiddleware "github.com/yi-nology/octopus-v2/internal/modules/apikey/transport/middleware"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/wasm"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	domain2 "github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	exthttp "github.com/yi-nology/octopus-v2/internal/modules/ext/transport/http"
	ingressdelivery "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/delivery"
	ingressmysql "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/mysql"
	ingresssource "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/source"
	ingressvalidate "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/validate"
	ingressapp "github.com/yi-nology/octopus-v2/internal/modules/ingress/app"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/platform/keyedlimiter"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/migrations"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

// TestExtIntegrationFlow 集成方闭环：管理面建 key → ext/quick 出站（WASM onebot）
// → 错 key 401 → 停用 401 → burst 429。
func TestExtIntegrationFlow(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/onebot", filepath.Join(dir, "onebot.wasm"))

	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"status":"ok","retcode":0}`))
	}))
	defer srv.Close()

	ctx := context.Background()
	host, err := botwasm.New(ctx, dir, botwasm.Options{MaxInstances: 1, CallTimeout: 10 * time.Second})
	require.NoError(t, err)
	defer host.Close(ctx)

	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, migrations.All()))
	cipher, err := channelsecretx.NewCipher("test-key", nil)
	require.NoError(t, err)

	channelRepo := channelmysql.NewRepository(db)
	templateRepo := templatemysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	ingestRepo := ingressmysql.NewIngestRepository(db)
	ingestTicketRepo := ingressmysql.NewTicketRepository(db)
	agentRepo := agentmysql.NewSessionRepository(db)
	apikeyRepo := apikeymysql.NewRepository(db)

	channelApp := channelapp.New(channelRepo, cipher, channelwasm.NewCatalog(host), id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp,
		deliverywasm.NewNotifier(host), id.NewULID(), clock.System{},
		domain2.RetryPolicy{MaxAttempts: 2, Base: time.Second, Max: time.Minute})
	agentApp := agentapp.New(agentRepo, ingressdelivery.NewDeliverer(deliveryApp), id.NewULID(), clock.System{})
	ingressApp := ingressapp.New(ingestRepo, ingestTicketRepo,
		ingresssource.NewRegistry(ingresssource.Prometheus{}, ingresssource.Zeus{}, ingresssource.Agent{}),
		templateApp, ingressdelivery.NewDeliverer(deliveryApp),
		ingressvalidate.NewChecker(channelApp, templateApp),
		id.NewULID(), clock.System{})
	_ = ingressApp
	apikeyApp := apikeyapp.New(apikeyRepo, id.NewULID(), clock.System{})

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "onebot-ext", Type: "onebot",
		Config: map[string]any{
			"api_base": srv.URL, "target_type": "group", "target_id": "5", "access_token": "t",
		},
	})
	require.NoError(t, err)

	// 管理面 HTTP（JWT 身份）建 key
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1", AdminRoleIDs: []string{"1"}}))
	apikeyhttp.New(apikeyApp).Register(h)
	limiter := keyedlimiter.New[string](2, 60) // burst 2 → 第 3 次 429
	apiKeyMW := apikeymiddleware.New(apikeyApp, limiter)
	exthttp.New(deliveryApp, agentApp, apiKeyMW).Register(h)

	perform := func(method, path, body string, headers ...ut.Header) *ut.ResponseRecorder {
		var b *ut.Body
		if body != "" {
			b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
		}
		return ut.PerformRequest(h.Engine, method, path, b, append([]ut.Header{
			{Key: "Content-Type", Value: "application/json"},
		}, headers...)...)
	}

	resp := perform("POST", "/api/v1/apikeys", `{"name":"ci"}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			Key struct {
				ID string `json:"id"`
			} `json:"key"`
			Secret string `json:"secret"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	// ext/quick：有效 key → 202 → worker tick → WASM 出站
	resp = perform("POST", "/api/v1/ext/send/quick",
		`{"channel_id":"`+ch.ID+`","content":"from ext"}`,
		ut.Header{Key: "X-API-Key", Value: created.Data.Secret})
	require.Equal(t, 202, resp.Code, resp.Body.String())
	var job struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &job))

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute,
	}, clock.System{})
	require.NoError(t, w.Tick(ctx))
	require.Equal(t, 1, hits)

	// 错 key → 401
	resp = perform("POST", "/api/v1/ext/send/quick",
		`{"channel_id":"x","content":"x"}`,
		ut.Header{Key: "X-API-Key", Value: "ok_deadbeefdeadbeefdeadbeefdeadbeef"})
	require.Equal(t, 401, resp.Code)

	// burst 2 用完（前面成功 1 次 + 错 key 不占桶）→ 第 2 次成功、第 3 次 429
	resp = perform("POST", "/api/v1/ext/send/quick",
		`{"channel_id":"`+ch.ID+`","content":"second"}`,
		ut.Header{Key: "X-API-Key", Value: created.Data.Secret})
	require.Equal(t, 202, resp.Code)
	resp = perform("POST", "/api/v1/ext/send/quick",
		`{"channel_id":"`+ch.ID+`","content":"third"}`,
		ut.Header{Key: "X-API-Key", Value: created.Data.Secret})
	require.Equal(t, 429, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "rate_limited")

	// 停用 → 401（且不占限流桶）
	off := false
	_, err = apikeyApp.Update(ctx, apikeyapp.UpdateCommand{
		OwnerID: "u1", PublicID: created.Data.Key.ID, Enabled: &off,
	})
	require.NoError(t, err)
	resp = perform("POST", "/api/v1/ext/send/quick",
		`{"channel_id":"x","content":"x"}`,
		ut.Header{Key: "X-API-Key", Value: created.Data.Secret})
	require.Equal(t, 401, resp.Code)
	_ = job
}
