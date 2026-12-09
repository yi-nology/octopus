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
	"github.com/yi-nology/octopus-v2/internal/kernel/pagination"
	agentmysql "github.com/yi-nology/octopus-v2/internal/modules/agent/adapter/mysql"
	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/wasm"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	domain2 "github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	inboxdelivery "github.com/yi-nology/octopus-v2/internal/modules/inbox/adapter/delivery"
	inboxmysql "github.com/yi-nology/octopus-v2/internal/modules/inbox/adapter/mysql"
	inboxapp "github.com/yi-nology/octopus-v2/internal/modules/inbox/app"
	ingressdelivery "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/delivery"
	ingressmysql "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/mysql"
	ingresssource "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/source"
	ingressvalidate "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/validate"
	ingressapp "github.com/yi-nology/octopus-v2/internal/modules/ingress/app"
	ingressdomain "github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
	subscribermysql "github.com/yi-nology/octopus-v2/internal/modules/subscriber/adapter/mysql"
	subscriberapp "github.com/yi-nology/octopus-v2/internal/modules/subscriber/app"
	subdomain "github.com/yi-nology/octopus-v2/internal/modules/subscriber/domain"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/migrations"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

// TestInboxAndDigestFlow 入站事件 → inbox 落箱 → 已读 → digest 聚合发送 → 订阅人合并路由。
func TestInboxAndDigestFlow(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/onebot", filepath.Join(dir, "onebot.wasm"))

	var hits int
	var lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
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
	inboxRepo := inboxmysql.NewItemRepository(db)
	digestRepo := inboxmysql.NewDigestConfigRepository(db)
	subRepo := subscribermysql.NewPreferenceRepository(db)

	channelApp := channelapp.New(channelRepo, cipher, channelwasm.NewCatalog(host), id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp,
		deliverywasm.NewNotifier(host), id.NewULID(), clock.System{},
		domain2.RetryPolicy{MaxAttempts: 2, Base: time.Second, Max: time.Minute})
	agentApp := agentapp.New(agentRepo, ingressdelivery.NewDeliverer(deliveryApp), id.NewULID(), clock.System{})
	inboxApp := inboxapp.New(inboxRepo, digestRepo, templateApp, inboxdelivery.NewDeliverer(deliveryApp),
		id.NewULID(), clock.System{})
	subscriberApp := subscriberapp.New(subRepo, clock.System{})
	ingressApp := ingressapp.New(ingestRepo, ingestTicketRepo,
		ingresssource.NewRegistry(ingresssource.Prometheus{}, ingresssource.Zeus{}, ingresssource.Agent{}),
		templateApp, ingressdelivery.NewDeliverer(deliveryApp),
		ingressvalidate.NewChecker(channelApp, templateApp),
		id.NewULID(), clock.System{}).WithSessionHook(agentApp).
		WithInboxRecorder(inboxApp).WithSubscriberResolver(subscriberApp)

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "onebot-inbox", Type: "onebot",
		Config: map[string]any{
			"api_base": srv.URL, "target_type": "group", "target_id": "7", "access_token": "t",
		},
	})
	require.NoError(t, err)

	// 规则动作：直连通道 + 订阅人（解析为同一通道 → 去重后一次出站）
	_, token, err := ingressApp.CreateIngest(ctx, ingressapp.CreateIngestCommand{
		OwnerID: "u1", Name: "am", Source: "prometheus",
		Config: ingressdomain.Config{
			Targets: []string{ch.ID},
			Rules: []ingressdomain.Rule{{
				Match:   ingressdomain.RuleMatch{},
				Actions: []ingressdomain.RuleAction{{Channels: []string{ch.ID}, Subscribers: []string{"u1"}}},
			}},
		},
	})
	require.NoError(t, err)

	// 订阅 u1 → 同一通道（与直连去重）
	pref := (&subPref{uid: "u1", channels: []string{ch.ID}}).toDomain(t)
	require.NoError(t, subRepo.Upsert(ctx, pref))

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute,
	}, clock.System{})

	payload := `{"version":"4","status":"firing","alerts":[{"status":"firing",
		"labels":{"alertname":"HighCPU","instance":"i1","severity":"critical"},
		"annotations":{"summary":"cpu"},"fingerprint":"fp-ib"}]}`
	res, err := ingressApp.HandleIngest(ctx, token, "", []byte(payload))
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.NoError(t, w.Tick(ctx))

	// 去重断言：同一通道只投一次（hits==1）
	require.Equal(t, 1, hits, "subscribers+channels 合并去重后一次出站")

	// inbox 落箱（1 条未读）
	unread, err := inboxApp.UnreadCount(ctx, "u1")
	require.NoError(t, err)
	require.Equal(t, int64(1), unread)

	list, err := inboxApp.List(ctx, "u1", true, "", "", mkPage())
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.NotEmpty(t, list.Items[0].Content)

	// 已读 → 归零
	read, err := inboxApp.Read(ctx, "u1", nil, true)
	require.NoError(t, err)
	require.Equal(t, int64(1), read)
	unread, _ = inboxApp.UnreadCount(ctx, "u1")
	require.Equal(t, int64(0), unread)

	// digest：到期聚合（该行已读但未消化）→ 发送 + 标记
	enabled := true
	// WindowHours=2、tick 在 +1h：cutoff = now-1h，落在事件落箱之前，聚合必含该行
	_, err = inboxApp.CreateDigest(ctx, inboxapp.UpsertDigestCommand{
		OwnerID: "u1", Name: "daily", ChannelID: ch.ID, WindowHours: 2, Enabled: &enabled,
	})
	require.NoError(t, err)
	n, err := inboxApp.DigestTick(ctx, time.Now().UTC().Add(1*time.Hour), 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.NoError(t, w.Tick(ctx)) // digest 摘要同样走 outbox 异步出站
	require.Equal(t, 2, hits)       // 出站第二次（digest 摘要）
	require.Contains(t, lastBody, "共 1 条")
}

// ---- helpers ----

type subPref struct {
	uid      string
	channels []string
}

func (p *subPref) toDomain(t *testing.T) *subdomain.Preference {
	now := time.Now().UTC()
	return &subdomain.Preference{
		UID: p.uid, Channels: p.channels, Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
}

func mkPage() pagination.Page {
	return pagination.New(1, 20)
}
