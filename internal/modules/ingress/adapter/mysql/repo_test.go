package mysql

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/modules/ingress/port"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

func newRepos(t *testing.T) (*IngestRepository, *TicketRepository) {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	return NewIngestRepository(db), NewTicketRepository(db)
}

func newIngest(t *testing.T, publicID, token string) *domain.Ingest {
	now := time.Now().UTC()
	ing, err := domain.NewIngest(publicID, "u1", "am-prod", "prometheus", token, domain.Config{
		Targets: []string{"01JC1"},
		Rules: []domain.Rule{{
			Name: "crit", Match: domain.RuleMatch{Severity: []string{"critical"}},
			Actions: []domain.RuleAction{{Channels: []string{"01JC2"}}},
			Dedup:   &domain.RuleDedup{GroupBy: []string{"alertname"}, WindowSeconds: 300},
		}},
	}, now)
	require.NoError(t, err)
	return ing
}

func TestIngestCRUDAndToken(t *testing.T) {
	repo, _ := newRepos(t)
	ing := newIngest(t, "01JING", "tok-1")
	require.NoError(t, repo.Create(context.Background(), ing))

	got, err := repo.GetByToken(context.Background(), "tok-1")
	require.NoError(t, err)
	require.Equal(t, "am-prod", got.Name)
	require.Len(t, got.Config.Rules, 1)

	_, err = repo.GetByToken(context.Background(), "missing")
	require.ErrorIs(t, err, domain.ErrNotFound)

	dup := newIngest(t, "01JING2", "tok-1")
	err = repo.Create(context.Background(), dup)
	require.ErrorIs(t, err, domain.ErrTokenConflict)

	got2, err := repo.GetByPublicID(context.Background(), "u1", "01JING")
	require.NoError(t, err)
	require.Equal(t, "am-prod", got2.Name)
	_, err = repo.GetByPublicID(context.Background(), "u2", "01JING")
	require.ErrorIs(t, err, domain.ErrNotFound)

	require.NoError(t, repo.Archive(context.Background(), "u1", "01JING"))
	got3, _ := repo.GetByPublicID(context.Background(), "u1", "01JING")
	require.Equal(t, domain.IngestArchived, got3.Status)

	rows, total, err := repo.List(context.Background(), port.IngestFilter{OwnerID: "u1", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows, 1)
}

// 唯一键冲突归类：owner+name 冲突与 token 冲突必须可区分（否则重名报 token 冲突）。
func TestIngestDuplicateNameVsTokenConflict(t *testing.T) {
	repo, _ := newRepos(t)
	ctx := context.Background()
	ing := newIngest(t, "01JN1", "tok-n1")
	require.NoError(t, repo.Create(ctx, ing))

	dupName := newIngest(t, "01JN2", "tok-n2")
	require.ErrorIs(t, repo.Create(ctx, dupName), domain.ErrNameConflict)

	dupTok := newIngest(t, "01JN3", "tok-n1")
	dupTok.Name = "other"
	require.ErrorIs(t, repo.Create(ctx, dupTok), domain.ErrTokenConflict)

	ing2 := newIngest(t, "01JN4", "tok-n4")
	ing2.Name = "other-2"
	require.NoError(t, repo.Create(ctx, ing2))
	ing2.Name = ing.Name
	require.ErrorIs(t, repo.Update(ctx, ing2), domain.ErrNameConflict)
	ing2.Name = "renamed"
	ing2.Token = "tok-n1"
	require.ErrorIs(t, repo.Update(ctx, ing2), domain.ErrTokenConflict)
}

func TestTicketUpsertSuppressEscalate(t *testing.T) {
	repo, tickets := newRepos(t)
	ing := newIngest(t, "01JING", "tok-1")
	require.NoError(t, repo.Create(context.Background(), ing))

	now := time.Now().UTC()
	tk := &domain.Ticket{
		PublicID: "01JT1", OwnerID: "u1", IngestID: ing.ID, Fingerprint: "fp-1",
		Source: "prometheus", Status: domain.StatusFiring, Severity: "critical",
		Title: "HighCPU", LastMessage: "alert body",
		FirstSeenAt: now, LastNotifiedAt: now,
		EscalateTargets: []string{"01JESC"}, EscalateAfterMin: 1, EscalateMax: 3,
	}
	require.NoError(t, tickets.Create(context.Background(), tk))
	require.NotZero(t, tk.ID)

	dup := &domain.Ticket{PublicID: "01JT2", OwnerID: "u1", IngestID: ing.ID, Fingerprint: "fp-1"}
	require.NoError(t, tickets.Create(context.Background(), dup))
	require.Equal(t, tk.ID, dup.ID)

	got, err := tickets.FindByFingerprint(context.Background(), ing.ID, "fp-1")
	require.NoError(t, err)
	require.Equal(t, "HighCPU", got.Title)

	require.NoError(t, tickets.IncrementSuppressed(context.Background(), tk.ID))
	got, _ = tickets.FindByFingerprint(context.Background(), ing.ID, "fp-1")
	require.Equal(t, 1, got.SuppressedCount)

	// 未到期：after=1min，刚通知过
	due, err := tickets.EscalateDue(context.Background(), now.Add(2*time.Minute), now, 10)
	require.NoError(t, err)
	require.Empty(t, due)
	_ = due

	// 到期：before 判定时刻在 last_notified 之后 2 分钟
	future := now.Add(2 * time.Minute)
	due, err = tickets.EscalateDue(context.Background(), future.Add(time.Minute), future, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, tk.ID, due[0].ID)

	require.NoError(t, tickets.MarkEscalated(context.Background(), tk.ID, future))
	got, _ = tickets.FindByFingerprint(context.Background(), ing.ID, "fp-1")
	require.Equal(t, 1, got.EscalatedCount)
	require.NotNil(t, got.LastEscalatedAt)

	// 已升级 1 次且 max=3 → 仍 due；再 mark 到 max → 不再 due
	require.NoError(t, tickets.Resolve(context.Background(), tk.ID, future))
	got, _ = tickets.FindByFingerprint(context.Background(), ing.ID, "fp-1")
	require.Equal(t, domain.StatusResolved, got.Status)
	due, err = tickets.EscalateDue(context.Background(), future.Add(time.Hour), future, 10)
	require.NoError(t, err)
	require.Empty(t, due)
}

func TestTicketEscalateDueDoesNotStarveBehindNotDue(t *testing.T) {
	_, tickets := newRepos(t)
	ctx := context.Background()
	now := time.Now().UTC()
	mk := func(pub, fp string, last time.Time, afterMin int) {
		tk := &domain.Ticket{
			PublicID: pub, OwnerID: "u1", IngestID: 1, Fingerprint: fp,
			Source: "prometheus", Status: domain.StatusFiring, Title: "t", LastMessage: "m",
			FirstSeenAt: last, LastNotifiedAt: last,
			EscalateTargets: []string{"01JESC"}, EscalateAfterMin: afterMin, EscalateMax: 3,
		}
		require.NoError(t, tickets.Create(ctx, tk))
	}
	// 前两条 last_notified_at 更早但 after_min 很大（未到期），按 SQL Limit=1 会饿死第三条
	mk("01JT1", "fp-1", now.Add(-30*time.Minute), 120)
	mk("01JT2", "fp-2", now.Add(-25*time.Minute), 120)
	mk("01JT3", "fp-3", now.Add(-20*time.Minute), 10) // 已到期

	due, err := tickets.EscalateDue(ctx, now, now, 1)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, "01JT3", due[0].PublicID)
}
