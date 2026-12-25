package app

import (
	"context"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/delivery/adapter/notifier"
	"github.com/yi-nology/octopus/internal/modules/delivery/port"
)

// TestMetricsRecordSendOutcome 投递结果指标按 bot 维度计数：成功与失败分别 +1。
// 用独有的 bot 标签保证断言不受同进程其它用例的累加影响。
func TestMetricsRecordSendOutcome(t *testing.T) {
	const bot = "metric-test-bot"
	ch := enabledChannel()
	ch.Type = bot

	okBefore := testutil.ToFloat64(sendTotal.WithLabelValues(bot, "success"))
	a := newApp(&fakeJobs{job: processingJob(1)}, &fakeAttempts{},
		&fakeChannels{snap: ch}, &fakeTemplates{}, notifier.NewNoop())
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.Equal(t, okBefore+1, testutil.ToFloat64(sendTotal.WithLabelValues(bot, "success")))

	failBefore := testutil.ToFloat64(sendTotal.WithLabelValues(bot, "failure"))
	n := notifier.NewNoop()
	n.Result = port.Result{StatusCode: 500, Body: "boom"}
	a2 := newApp(&fakeJobs{job: processingJob(1)}, &fakeAttempts{},
		&fakeChannels{snap: ch}, &fakeTemplates{}, n)
	require.NoError(t, a2.ProcessJob(context.Background(), 1))
	require.Equal(t, failBefore+1, testutil.ToFloat64(sendTotal.WithLabelValues(bot, "failure")))
}
