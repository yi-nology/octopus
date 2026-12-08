package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetryDelay(t *testing.T) {
	p := RetryPolicy{MaxAttempts: 5, Base: time.Second, Max: 5 * time.Minute}
	require.Equal(t, time.Second, p.Delay(1, 0))
	require.Equal(t, 2*time.Second, p.Delay(2, 0))
	require.Equal(t, 4*time.Second, p.Delay(3, 0))
	require.Equal(t, 10*time.Second, p.Delay(1, 10*time.Second))
	require.Equal(t, 5*time.Minute, p.Delay(20, 0))
}

func TestJobTransitions(t *testing.T) {
	now := time.Now().UTC()
	j := NewJob("01J", "u1", 1, "k", Payload{Content: "x"}, 5, now)
	require.Equal(t, JobPending, j.Status)
	require.NoError(t, j.MarkProcessing(now))
	require.Equal(t, JobProcessing, j.Status)
	require.Equal(t, 1, j.AttemptCount)
	require.Error(t, j.MarkProcessing(now))

	future := now.Add(time.Second)
	require.NoError(t, j.ScheduleRetry(future, "rate_limited", "slow down", now))
	require.Equal(t, JobPending, j.Status)
	require.Equal(t, future, j.NextAttemptAt)
	require.Nil(t, j.StartedAt)

	require.NoError(t, j.MarkProcessing(now))
	require.NoError(t, j.Succeed(now))
	require.Equal(t, JobSucceeded, j.Status)
	require.NotNil(t, j.FinishedAt)
	require.Error(t, j.Fail(now, "x", "y"))
}

func TestJobFail(t *testing.T) {
	now := time.Now().UTC()
	j := NewJob("01J", "u1", 1, "", Payload{Content: "x"}, 1, now)
	require.NoError(t, j.MarkProcessing(now))
	require.NoError(t, j.Fail(now, "upstream_error", "boom"))
	require.Equal(t, JobFailed, j.Status)
	require.Equal(t, "upstream_error", j.LastErrorCode)
}

func TestNewAttempt(t *testing.T) {
	now := time.Now().UTC()
	a := NewAttempt(1, 2, AttemptFailed, 500, 12, "body", "upstream_error", "boom", now, now)
	require.Equal(t, 2, a.AttemptNo)
	require.NotNil(t, a.HTTPStatus)
	require.Equal(t, 500, *a.HTTPStatus)
	require.NotNil(t, a.FinishedAt)

	b := NewAttempt(1, 1, AttemptSuccess, 0, 1, "", "", "", now, now)
	require.Nil(t, b.HTTPStatus)
}
