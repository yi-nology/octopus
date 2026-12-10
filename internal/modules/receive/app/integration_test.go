package app_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/kernel/pagination"
	agentmysql "github.com/yi-nology/octopus-v2/internal/modules/agent/adapter/mysql"
	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	agentdomain "github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/wasm"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	deliverydomain "github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	inboxdelivery "github.com/yi-nology/octopus-v2/internal/modules/inbox/adapter/delivery"
	inboxmysql "github.com/yi-nology/octopus-v2/internal/modules/inbox/adapter/mysql"
	inboxapp "github.com/yi-nology/octopus-v2/internal/modules/inbox/app"
	ingressdelivery "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/delivery"
	receiveagent "github.com/yi-nology/octopus-v2/internal/modules/receive/adapter/agent"
	receivechannel "github.com/yi-nology/octopus-v2/internal/modules/receive/adapter/channelapp"
	receivedelivery "github.com/yi-nology/octopus-v2/internal/modules/receive/adapter/delivery"
	receiveinbox "github.com/yi-nology/octopus-v2/internal/modules/receive/adapter/inbox"
	receiveapp "github.com/yi-nology/octopus-v2/internal/modules/receive/app"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
	"github.com/yi-nology/octopus-v2/migrations"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

func TestReceiveToAgentConfirmationAndInbox(t *testing.T) {
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, migrations.All()))

	dir, err := os.MkdirTemp("", "octopus-receive-e2e-")
	require.NoError(t, err)
	testkit.BuildWASM(t, "./internal/testkit/fixtures/longpoll", filepath.Join(dir, "longpoll.wasm"))
	host, err := botwasm.New(context.Background(), dir, botwasm.Options{
		MaxInstances: 2, HTTPTimeout: 5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = host.Close(context.Background()) })

	msgs := make(chan map[string]any, 8)
	srv := newPollServer(t, msgs)

	cipher, err := channelsecretx.NewCipher("test-encryption-key", nil)
	require.NoError(t, err)
	catalog := channelwasm.NewCatalog(host)
	channelApp := channelapp.New(channelmysql.NewRepository(db), cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templatemysql.NewRepository(db), id.NewULID(), clock.System{})
	deliveryRepo := deliverymysql.NewRepository(db)
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp,
		deliverywasm.NewNotifier(host), id.NewULID(), clock.System{},
		deliverydomain.RetryPolicy{MaxAttempts: 3, Base: time.Second, Max: time.Minute})
	agentRepo := agentmysql.NewSessionRepository(db)
	agentApp := agentapp.New(agentRepo, ingressdelivery.NewDeliverer(deliveryApp), id.NewULID(), clock.System{})
	inboxApp := inboxapp.New(inboxmysql.NewItemRepository(db), inboxmysql.NewDigestConfigRepository(db),
		templateApp, inboxdelivery.NewDeliverer(deliveryApp), id.NewULID(), clock.System{})

	ctx := context.Background()
	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "longpoll", Type: "longpoll",
		Config: map[string]any{"poll_url": srv.URL},
	})
	require.NoError(t, err)

	const sessionPublicID = "01JG8Z3W5V7Q8M9N0P1R2S3T4V"
	now := time.Now().UTC()
	require.NoError(t, agentRepo.Create(ctx, &agentdomain.Session{
		PublicID: sessionPublicID, OwnerID: "u1", IngestID: 1, SessionID: "sid-1",
		Agent: "zcode", State: agentdomain.StateWaitingPermission, Priority: agentdomain.PriorityUrgent,
		ReminderWorthy: true, LastEvent: "permission_request",
		FirstSeenAt: now, LastEventAt: now,
	}))

	sink := receiveapp.NewSink(
		receiveagent.New(agentApp),
		receivedelivery.New(deliveryApp),
		receiveinbox.New(inboxApp),
		clock.System{},
	)
	mgr := receiveapp.NewManager(host, receivechannel.New(channelApp), sink, receiveapp.ManagerOptions{
		Interval: 20 * time.Millisecond, Timeout: 150 * time.Millisecond,
	})
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { _ = mgr.Run(runCtx); close(done) }()

	require.Eventually(t, func() bool { return mgr.Running() == 1 }, 60*time.Second, 20*time.Millisecond,
		"receive loop did not start")

	// 1) IM 指令确认 → 会话 approve + 同通道回执 job
	msgs <- map[string]any{
		"chat_id": "chat-1", "from_id": "42", "from_name": "Murphy", "content": "ok " + sessionPublicID,
	}
	require.Eventually(t, func() bool {
		jobs, total, err := deliveryRepo.ListByOwner(ctx, "u1", "", 1, 10)
		return err == nil && total >= 1 && len(jobs) == 1 &&
			jobs[0].ChannelID != 0
	}, 60*time.Second, 50*time.Millisecond, "confirmation reply was not enqueued")

	jobs, _, err := deliveryRepo.ListByOwner(ctx, "u1", "", 1, 10)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Contains(t, jobs[0].Payload.Content, "已确认")
	require.Contains(t, jobs[0].Payload.Content, sessionPublicID)

	sess, err := agentRepo.GetByPublicID(ctx, "u1", sessionPublicID)
	require.NoError(t, err)
	require.Equal(t, agentdomain.StateRunning, sess.State)
	require.Equal(t, "approve", sess.LastAckAction)
	require.Equal(t, "Murphy", sess.AckedBy)

	// 2) 普通消息 → 站内收件箱
	msgs <- map[string]any{"chat_id": "chat-1", "from_name": "Alice", "content": "发布取消了吗？"}
	require.Eventually(t, func() bool {
		res, err := inboxApp.List(ctx, "u1", true, "", "", pagination.Page{Page: 1, Size: 10})
		return err == nil && res.Pagination.Total == 1
	}, 60*time.Second, 50*time.Millisecond, "plain IM message was not recorded to inbox")

	res, err := inboxApp.List(ctx, "u1", true, "", "", pagination.Page{Page: 1, Size: 10})
	require.NoError(t, err)
	require.Equal(t, "Alice", res.Items[0].Title)
	require.Equal(t, "longpoll", res.Items[0].Source)

	// 3) 通道归档 → 循环停止
	require.NoError(t, channelApp.ArchiveChannel(ctx, "u1", ch.ID))
	require.Eventually(t, func() bool { return mgr.Running() == 0 }, 30*time.Second, 20*time.Millisecond,
		"receive loop did not stop after channel archive")

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("manager did not stop")
	}
}
