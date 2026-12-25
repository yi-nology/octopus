package worker

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	oekitmetrics "github.com/oekit/metrics"
)

// dueJobs 本轮到期待投递任务数：持续为 0 说明队列健康；长期贴近 batch 上限
// 说明消费不过来了（配合 ticket 里的 attempts 指标判断是通道慢还是量太大）。
var dueJobs = promauto.With(oekitmetrics.Registry).NewGauge(prometheus.GaugeOpts{
	Name: "octopus_delivery_due_jobs",
	Help: "Jobs claimed (due) on the last outbox tick",
})
