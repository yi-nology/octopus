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
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/wasm"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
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

// TestIngressAlertFlow 全链路：建通道/接入端点 → 推 alertmanager 载荷（WASM onebot 出站）
// → 去重抑制 → resolved 关单。
func TestIngressAlertFlow(t *testing.T) {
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

	channelApp := channelapp.New(channelRepo, cipher, channelwasm.NewCatalog(host), id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp,
		deliverywasm.NewNotifier(host), id.NewULID(), clock.System{},
		domain.RetryPolicy{MaxAttempts: 2, Base: time.Second, Max: time.Minute})
	ingressApp := ingressapp.New(ingestRepo, ingestTicketRepo,
		ingresssource.NewRegistry(ingresssource.Prometheus{}, ingresssource.Zeus{}, ingresssource.Agent{}),
		templateApp, ingressdelivery.NewDeliverer(deliveryApp),
		ingressvalidate.NewChecker(channelApp, templateApp),
		id.NewULID(), clock.System{})

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "onebot-ingress", Type: "onebot",
		Config: map[string]any{
			"api_base": srv.URL, "target_type": "group", "target_id": "42", "access_token": "t",
		},
	})
	require.NoError(t, err)

	_, token, err := ingressApp.CreateIngest(ctx, ingressapp.CreateIngestCommand{
		OwnerID: "u1", Name: "am-prod", Source: "prometheus",
		Config: ingressdomain.Config{
			Targets: []string{ch.ID},
			Rules: []ingressdomain.Rule{{
				Name: "crit", Match: ingressdomain.RuleMatch{Severity: []string{"critical"}},
				Dedup:    &ingressdomain.RuleDedup{GroupBy: []string{"alertname", "instance"}, WindowSeconds: 300},
				Actions:  []ingressdomain.RuleAction{{Channels: []string{ch.ID}}},
				Escalate: &ingressdomain.RuleEscalate{AfterMinutes: 1, Channels: []string{ch.ID}, MaxRepeats: 1},
			}},
		},
	})
	require.NoError(t, err)
	require.NotEmpty(t, token)

	firing := `{"version":"4","status":"firing","alerts":[{"status":"firing",
		"labels":{"alertname":"HighCPU","instance":"i1","severity":"critical"},
		"annotations":{"summary":"cpu high"},"fingerprint":"fp-e2e"}]}`
	res, err := ingressApp.HandleIngest(ctx, token, "", []byte(firing))
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.NotEmpty(t, res.TicketPublicID)

	// 入站只入队，投递由 outbox worker 完成
	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute,
	}, clock.System{})
	require.NoError(t, w.Tick(ctx))
	require.Equal(t, "/send_group_msg", path)

	// 窗口内重复 → 抑制
	res2, err := ingressApp.HandleIngest(ctx, token, "", []byte(firing))
	require.NoError(t, err)
	require.True(t, res2.Suppressed)

	// 工单状态
	tk, err := ingressApp.GetTicket(ctx, "u1", res.TicketPublicID)
	require.NoError(t, err)
	require.Equal(t, "firing", tk.Status)
	require.Equal(t, 1, tk.SuppressedCount)

	// resolved → 关单 + 恢复通知
	resolved := `{"version":"4","status":"resolved","alerts":[{"status":"resolved",
		"labels":{"alertname":"HighCPU","instance":"i1","severity":"critical"}}]}`
	res3, err := ingressApp.HandleIngest(ctx, token, "", []byte(resolved))
	require.NoError(t, err)
	require.True(t, res3.Accepted)
	tk, err = ingressApp.GetTicket(ctx, "u1", res.TicketPublicID)
	require.NoError(t, err)
	require.Equal(t, "resolved", tk.Status)

	// 升级巡检：resolved 后不再升级
	n, err := ingressApp.EscalateTick(ctx, time.Now().UTC(), 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
}
