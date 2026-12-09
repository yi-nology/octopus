package e2e

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	agentmysql "github.com/yi-nology/octopus-v2/internal/modules/agent/adapter/mysql"
	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	"github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/wasm"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	domain2 "github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	ingressdelivery "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/delivery"
	ingressmysql "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/mysql"
	ingresssource "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/source"
	ingressvalidate "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/validate"
	ingressapp "github.com/yi-nology/octopus-v2/internal/modules/ingress/app"
	ingressdomain "github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/migrations"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

// TestAgentSessionFlow agent 通知闭环：permission_request → waiting + 提示行出站
// → HTTP confirm approve → ack 轮询 → deny 路径。
func TestAgentSessionFlow(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/onebot", filepath.Join(dir, "onebot.wasm"))

	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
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
		id.NewULID(), clock.System{}).WithSessionHook(agentApp)

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "onebot-agent", Type: "onebot",
		Config: map[string]any{
			"api_base": srv.URL, "target_type": "group", "target_id": "99", "access_token": "t",
		},
	})
	require.NoError(t, err)

	_, token, err := ingressApp.CreateIngest(ctx, ingressapp.CreateIngestCommand{
		OwnerID: "u1", Name: "agent-hook", Source: "agent",
		Config: ingressdomain.Config{
			Targets: []string{ch.ID},
			Rules: []ingressdomain.Rule{{
				Match:    ingressdomain.RuleMatch{Agent: "zcode", Event: "permission_request"},
				Actions:  []ingressdomain.RuleAction{{Channels: []string{ch.ID}}},
				Escalate: &ingressdomain.RuleEscalate{AfterMinutes: 1, Channels: []string{ch.ID}, MaxRepeats: 2},
			}},
		},
	})
	require.NoError(t, err)

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute,
	}, clock.System{})

	// 1) permission_request → waiting + 提示行 + 出站
	payload := `{"source":"agent","agent":"zcode","event":"permission_request",
		"session_id":"hook-s-1","title":"needs approval","message":"rm -rf /tmp",
		"project":"octopus","branch":"main","model":"glm"}`
	res, err := ingressApp.HandleIngest(ctx, token, "", []byte(payload))
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.NotEmpty(t, res.SessionID)
	require.NoError(t, w.Tick(ctx))
	require.Equal(t, "/send_group_msg", path)

	// 会话状态与提示行
	sess, err := agentApp.Get(ctx, "u1", res.SessionID)
	require.NoError(t, err)
	require.Equal(t, "waiting_permission", sess.State)
	require.Equal(t, "urgent", sess.Priority)

	// 2) ack 轮询：未确认
	found, acked, action, _, _, _, err := agentApp.LookupAck(ctx, "u1", "hook-s-1")
	require.NoError(t, err)
	require.True(t, found)
	require.False(t, acked)
	_ = action

	// 3) HTTP confirm approve → running + ack 记录
	reply, err := agentApp.Confirm(ctx, "u1", res.SessionID, domain.ConfirmApprove, "", "alice")
	require.NoError(t, err)
	require.Contains(t, reply, "alice")

	found, acked, action, by, _, _, err := agentApp.LookupAck(ctx, "u1", "hook-s-1")
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, acked)
	require.Equal(t, "approve", action)
	require.Equal(t, "alice", by)

	// 4) 提醒巡检：已 ack → 不提醒
	n, err := agentApp.EscalateTick(ctx, time.Now().UTC().Add(10*time.Minute), 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)

	// 5) 新 permission_request（重置 ack）→ deny → done + reason
	res2, err := ingressApp.HandleIngest(ctx, token, "", []byte(payload))
	require.NoError(t, err)
	require.NotEmpty(t, res2.SessionID)
	_, err = agentApp.Confirm(ctx, "u1", res2.SessionID, domain.ConfirmDeny, "太危险", "bob")
	require.NoError(t, err)
	sess2, err := agentApp.Get(ctx, "u1", res2.SessionID)
	require.NoError(t, err)
	require.Equal(t, "done", sess2.State)
	require.Equal(t, "deny", sess2.LastAckAction)
	require.Equal(t, "太危险", sess2.AckReason)

	// 6) 无 session_id 的事件不入会话
	noSid := `{"source":"agent","agent":"codex","event":"task_complete","title":"done"}`
	res3, err := ingressApp.HandleIngest(ctx, token, "", []byte(noSid))
	require.NoError(t, err)
	require.Empty(t, res3.SessionID)
}
