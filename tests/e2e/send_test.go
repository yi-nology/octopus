package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	channelcatalog "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/catalog"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/notifier"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/migrations"
)

func TestSendFlow(t *testing.T) {
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, migrations.All()))

	cipher, err := channelsecretx.NewCipher("test-key", nil)
	require.NoError(t, err)
	channelRepo := channelmysql.NewRepository(db)
	templateRepo := templatemysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	catalog := channelcatalog.NewStatic()

	channelApp := channelapp.New(channelRepo, cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	noop := notifier.NewNoop()
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp, noop,
		id.NewULID(), clock.System{}, domain.RetryPolicy{MaxAttempts: 3, Base: time.Second, Max: time.Minute})

	ctx := context.Background()
	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "ops-webhook", Type: "webhook",
		Config: map[string]any{"url": "https://example.com/hook"},
	})
	require.NoError(t, err)

	tpl, err := templateApp.CreateTemplate(ctx, templateapp.CreateTemplateCommand{
		OwnerID: "u1", Name: "deploy", Content: "deploy {{.version}}",
		Variables: []string{"version"},
	})
	require.NoError(t, err)

	job, err := deliveryApp.Enqueue(ctx, deliveryapp.EnqueueCommand{
		OwnerID: "u1", ChannelID: ch.ID, TemplateID: tpl.ID,
		Variables: map[string]any{"version": "v2"}, IdempotencyKey: "deploy-1",
	})
	require.NoError(t, err)
	require.Equal(t, string(domain.JobPending), job.Status)

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute,
	}, clock.System{})
	require.NoError(t, w.Tick(ctx))
	require.Equal(t, 1, noop.Count())
	require.Equal(t, "deploy v2", noop.Sent[0].Content)

	detail, err := deliveryApp.Get(ctx, "u1", job.ID)
	require.NoError(t, err)
	require.Equal(t, string(domain.JobSucceeded), detail.Status)
	require.Len(t, detail.Attempts, 1)
	require.Equal(t, "success", detail.Attempts[0].Status)
}
