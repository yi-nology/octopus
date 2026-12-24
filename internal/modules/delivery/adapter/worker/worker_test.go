package worker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	channelport "github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/internal/modules/delivery/adapter/mysql"
	"github.com/yi-nology/octopus/internal/modules/delivery/adapter/notifier"
	deliveryapp "github.com/yi-nology/octopus/internal/modules/delivery/app"
	"github.com/yi-nology/octopus/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus/internal/modules/delivery/port"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

type fakeChannels struct{}

func (fakeChannels) GetSnapshot(context.Context, string, string) (*channelport.Snapshot, error) {
	return fakeChannels{}.snapshot(), nil
}
func (fakeChannels) GetSnapshotByID(context.Context, uint64) (*channelport.Snapshot, error) {
	return fakeChannels{}.snapshot(), nil
}
func (fakeChannels) snapshot() *channelport.Snapshot {
	return &channelport.Snapshot{ID: 1, PublicID: "01JC", OwnerID: "u1", Type: "webhook", Status: "enabled",
		Config: map[string]any{"url": "https://x"}}
}

type fakeTemplates struct{}

func (fakeTemplates) RenderByID(context.Context, string, string, map[string]any) (string, error) {
	return "hello", nil
}
func (fakeTemplates) RenderText(_ context.Context, content string, _ map[string]any) (string, error) {
	return content, nil
}

type panicOnceNotifier struct {
	calls int
}

func (p *panicOnceNotifier) Send(context.Context, string, map[string]any, port.Message) (port.Result, error) {
	p.calls++
	if p.calls == 1 {
		panic("boom")
	}
	return port.Result{StatusCode: 200}, nil
}

// 单个 job 的 panic 不得打崩 worker：后续 job 仍需继续投递。
func TestTickRecoversJobPanicAndContinues(t *testing.T) {
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	repo := mysql.NewRepository(db)
	n := &panicOnceNotifier{}
	a := deliveryapp.New(repo, repo, fakeChannels{}, fakeTemplates{}, n, id.NewULID(), clock.System{},
		domain.RetryPolicy{MaxAttempts: 3, Base: time.Second, Max: time.Minute})
	w := New(a, repo, config.OutboxConfig{Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute}, clock.System{})

	now := time.Now().UTC()
	j1 := domain.NewJob("01J1", "u1", 1, "", domain.Payload{Content: "one", Format: "text"}, 3, now)
	j2 := domain.NewJob("01J2", "u1", 1, "", domain.Payload{Content: "two", Format: "text"}, 3, now)
	require.NoError(t, repo.Create(context.Background(), j1))
	require.NoError(t, repo.Create(context.Background(), j2))
	require.NoError(t, w.Tick(context.Background()))
	require.Equal(t, 2, n.calls)
	got, err := repo.GetByID(context.Background(), j2.ID)
	require.NoError(t, err)
	require.Equal(t, domain.JobSucceeded, got.Status)
}

func TestTickDeliversPendingJob(t *testing.T) {
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	repo := mysql.NewRepository(db)
	n := notifier.NewNoop()
	a := deliveryapp.New(repo, repo, fakeChannels{}, fakeTemplates{}, n, id.NewULID(), clock.System{},
		domain.RetryPolicy{MaxAttempts: 3, Base: time.Second, Max: time.Minute})
	w := New(a, repo, config.OutboxConfig{Interval: time.Hour, BatchSize: 10, StaleAfter: time.Minute}, clock.System{})

	now := time.Now().UTC()
	j := domain.NewJob("01J", "u1", 1, "", domain.Payload{Content: "hi", Format: "text"}, 3, now)
	require.NoError(t, repo.Create(context.Background(), j))
	require.NoError(t, w.Tick(context.Background()))
	require.Equal(t, 1, n.Count())

	got, err := repo.GetByID(context.Background(), j.ID)
	require.NoError(t, err)
	require.Equal(t, domain.JobSucceeded, got.Status)
}
