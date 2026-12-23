package mysql

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/agent/domain"
	"github.com/yi-nology/octopus/internal/modules/agent/port"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

func newRepo(t *testing.T) *SessionRepository {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	return NewSessionRepository(db)
}

func TestSessionCreateUpdateFind(t *testing.T) {
	repo := newRepo(t)
	now := time.Now().UTC()
	s := &domain.Session{
		PublicID: "01JS1", OwnerID: "u1", IngestID: 1, SessionID: "sid-1",
		Agent: "zcode", State: domain.StateRunning, Priority: domain.PriorityInfo,
		LastEvent: "task_complete", FirstSeenAt: now, LastEventAt: now,
	}
	require.NoError(t, repo.Create(context.Background(), s))

	got, err := repo.FindBySessionID(context.Background(), "u1", "sid-1")
	require.NoError(t, err)
	require.Equal(t, "01JS1", got.PublicID)

	other, err := repo.FindBySessionID(context.Background(), "u2", "sid-1")
	require.NoError(t, err)
	require.Nil(t, other)

	require.NoError(t, repo.Update(context.Background(), s))
	got, _ = repo.FindBySessionID(context.Background(), "u1", "sid-1")
	require.Equal(t, "sid-1", got.SessionID)

	gotPub, err := repo.GetByPublicID(context.Background(), "u1", "01JS1")
	require.NoError(t, err)
	require.Equal(t, "sid-1", gotPub.SessionID)
}

func TestSessionReminderDue(t *testing.T) {
	repo := newRepo(t)
	now := time.Now().UTC()
	s := &domain.Session{
		PublicID: "01JS2", OwnerID: "u1", IngestID: 1, SessionID: "sid-2",
		Agent: "zcode", State: domain.StateWaitingPermission, ReminderWorthy: true,
		Priority: domain.PriorityUrgent, LastEvent: "permission_request",
		LastNotification: "n", EscalateTargets: []string{"01JESC"},
		EscalateAfterMin: 1, EscalateMax: 2, FirstSeenAt: now, LastEventAt: now,
	}
	require.NoError(t, repo.Create(context.Background(), s))

	later := now.Add(2 * time.Minute)
	due, err := repo.ReminderDue(context.Background(), later, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)

	require.NoError(t, repo.MarkReminded(context.Background(), s.ID, later))
	require.True(t, s.EscalatedCount == 0) // MarkReminded 走 SQL 自增，内存对象不反映

	// 限次：count=1 < max=2 仍 due（到期时刻顺延到 last_escalated+after）
	due, _ = repo.ReminderDue(context.Background(), later.Add(time.Minute), 10)
	require.Len(t, due, 1)
	_ = repo.dbc(context.Background()).Exec(
		"UPDATE agent_sessions SET escalated_count = 2 WHERE public_id = ?", s.PublicID).Error
	due, _ = repo.ReminderDue(context.Background(), later.Add(2*time.Minute), 10)
	require.Empty(t, due)
}

func TestSessionReminderDueDoesNotStarveBehindNotDue(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	mk := func(pub, sid string, last time.Time, afterMin int) {
		s := &domain.Session{
			PublicID: pub, OwnerID: "u1", IngestID: 1, SessionID: sid,
			Agent: "zcode", State: domain.StateWaitingPermission, ReminderWorthy: true,
			Priority: domain.PriorityUrgent, LastEvent: "permission_request",
			LastNotification: "n", EscalateTargets: []string{"01JESC"},
			EscalateAfterMin: afterMin, EscalateMax: 3, FirstSeenAt: last, LastEventAt: last,
		}
		require.NoError(t, repo.Create(ctx, s))
	}
	mk("01JS1", "sid-1", now.Add(-30*time.Minute), 120)
	mk("01JS2", "sid-2", now.Add(-20*time.Minute), 10) // 已到期

	due, err := repo.ReminderDue(ctx, now, 1)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, "01JS2", due[0].PublicID)
}

func TestSessionListFilters(t *testing.T) {
	repo := newRepo(t)
	now := time.Now().UTC()
	mk := func(pub, state string, prio domain.Priority) *domain.Session {
		return &domain.Session{
			PublicID: pub, OwnerID: "u1", IngestID: 1, SessionID: pub + "-sid",
			Agent: "codex", State: domain.State(state), Priority: prio,
			FirstSeenAt: now, LastEventAt: now,
		}
	}
	require.NoError(t, repo.Create(context.Background(), mk("01JA", "waiting_permission", domain.PriorityUrgent)))
	require.NoError(t, repo.Create(context.Background(), mk("01JB", "running", domain.PriorityInfo)))

	rows, total, err := repo.List(context.Background(), port.SessionFilter{
		OwnerID: "u1", State: "waiting_permission", Page: 1, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows, 1)

	rows2, total, err := repo.List(context.Background(), port.SessionFilter{
		All: true, Priority: "urgent", Page: 1, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows2, 1)
}
