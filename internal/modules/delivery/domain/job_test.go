package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetryDelay(t *testing.T) {
	p := RetryPolicy{MaxAttempts: 5, Base: time.Second, Max: 5 * time.Minute}

	// 计算退避：指数增长 + 单边比例抖动（落在 [计算值, 计算值*1.2)）
	for attempt, base := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 3: 4 * time.Second} {
		var samples []time.Duration
		for i := 0; i < 30; i++ {
			d := p.Delay(attempt, 0)
			require.GreaterOrEqual(t, d, base, "attempt=%d 不得低于计算值", attempt)
			require.Less(t, d, time.Duration(float64(base)*1.2), "attempt=%d 越出抖动量程", attempt)
			samples = append(samples, d)
		}
		// 抖动生效：同档多次取值不应恒等
		var distinct bool
		for _, d := range samples[1:] {
			if d != samples[0] {
				distinct = true
				break
			}
		}
		require.True(t, distinct, "attempt=%d 退避应有抖动（取样恒等）", attempt)
	}

	// 服务端建议：精确生效（不叠抖动）且受 Max 封顶
	require.Equal(t, 10*time.Second, p.Delay(1, 10*time.Second))
	require.Equal(t, 5*time.Minute, p.Delay(1, time.Hour))

	// 深档：封顶后恒等于 Max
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
