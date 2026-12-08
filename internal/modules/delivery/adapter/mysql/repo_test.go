package mysql

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

func newRepo(t *testing.T) *Repository {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	return NewRepository(db)
}

func newJob(publicID string, key string) *domain.Job {
	return domain.NewJob(publicID, "u1", 1, key, domain.Payload{Content: "hi", Format: "text"}, 5, time.Now().UTC())
}

func TestCreateGetIdempotency(t *testing.T) {
	repo := newRepo(t)
	j := newJob("01J1", "idem-1")
	require.NoError(t, repo.Create(context.Background(), j))
	require.NotZero(t, j.ID)

	got, err := repo.GetByPublicID(context.Background(), "u1", "01J1")
	require.NoError(t, err)
	require.Equal(t, "hi", got.Payload.Content)

	byKey, err := repo.GetByIdempotency(context.Background(), 1, "idem-1")
	require.NoError(t, err)
	require.Equal(t, j.ID, byKey.ID)

	err = repo.Create(context.Background(), newJob("01J2", "idem-1"))
	require.Equal(t, kerrors.CodeIdempotencyConflict, kerrors.CodeOf(err))
}

func TestClaimScheduleAndSucceed(t *testing.T) {
	repo := newRepo(t)
	j := newJob("01J1", "")
	require.NoError(t, repo.Create(context.Background(), j))

	claimed, err := repo.ClaimNext(context.Background(), 10, time.Now().UTC())
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.Equal(t, 1, claimed[0].AttemptCount)
	require.Equal(t, domain.JobProcessing, claimed[0].Status)

	claimed, err = repo.ClaimNext(context.Background(), 10, time.Now().UTC())
	require.NoError(t, err)
	require.Empty(t, claimed)

	require.NoError(t, repo.ScheduleRetry(context.Background(), j.ID, time.Now().UTC().Add(-time.Second), "rate_limited", "slow"))
	claimed, err = repo.ClaimNext(context.Background(), 10, time.Now().UTC())
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.Equal(t, 2, claimed[0].AttemptCount)

	require.NoError(t, repo.MarkSucceeded(context.Background(), j.ID, time.Now().UTC()))
	got, err := repo.GetByID(context.Background(), j.ID)
	require.NoError(t, err)
	require.Equal(t, domain.JobSucceeded, got.Status)
}

func TestRequeueStaleAndAttempts(t *testing.T) {
	repo := newRepo(t)
	j := newJob("01J1", "")
	require.NoError(t, repo.Create(context.Background(), j))
	_, err := repo.ClaimNext(context.Background(), 10, time.Now().UTC())
	require.NoError(t, err)

	n, err := repo.RequeueStale(context.Background(), time.Now().UTC().Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	got, err := repo.GetByID(context.Background(), j.ID)
	require.NoError(t, err)
	require.Equal(t, domain.JobPending, got.Status)

	now := time.Now().UTC()
	require.NoError(t, repo.CreateAttempt(context.Background(), domain.NewAttempt(j.ID, 1, domain.AttemptFailed, 500, 10, "x", "upstream_error", "boom", now, now)))
	attempts, err := repo.ListByJobID(context.Background(), j.ID)
	require.NoError(t, err)
	require.Len(t, attempts, 1)
	require.Equal(t, 500, *attempts[0].HTTPStatus)
}
