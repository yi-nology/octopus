package e2e

import (
	"context"
	"encoding/json"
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
	domain2 "github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/migrations"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

// TestMatrixBotSend P6 批次代表：matrix（loopback 能力 + txnId 路径 + Bearer）。
func TestMatrixBotSend(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/matrix", filepath.Join(dir, "matrix.wasm"))

	var path, auth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"event_id":"$e1"}`))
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

	channelApp := channelapp.New(channelmysql.NewRepository(db), cipher, channelwasm.NewCatalog(host),
		id.NewULID(), clock.System{})
	templateApp := templateapp.New(templatemysql.NewRepository(db), id.NewULID(), clock.System{})
	deliveryRepo := deliverymysql.NewRepository(db)
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp,
		deliverywasm.NewNotifier(host), id.NewULID(), clock.System{},
		domain2.RetryPolicy{MaxAttempts: 2, Base: time.Second, Max: time.Minute})

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "matrix-room", Type: "matrix",
		Config: map[string]any{
			"homeserver_url": srv.URL, "access_token": "mtok", "room_id": "!room:test",
		},
	})
	require.NoError(t, err)

	tpl, err := templateApp.CreateTemplate(ctx, templateapp.CreateTemplateCommand{
		OwnerID: "u1", Name: "m", Content: "hi {{.who}}", Variables: []string{"who"},
	})
	require.NoError(t, err)

	job, err := deliveryApp.Enqueue(ctx, deliveryapp.EnqueueCommand{
		OwnerID: "u1", ChannelID: ch.ID, TemplateID: tpl.ID, Variables: map[string]any{"who": "matrix"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, job.ID)

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 5, StaleAfter: time.Minute,
	}, clock.System{})
	require.NoError(t, w.Tick(ctx))

	require.Contains(t, path, "/_matrix/client/v3/rooms/")
	require.Contains(t, path, "/send/m.room.message/")
	require.Equal(t, "Bearer mtok", auth)
	require.Equal(t, "m.text", body["msgtype"])
	require.Equal(t, "hi matrix", body["body"])
}
