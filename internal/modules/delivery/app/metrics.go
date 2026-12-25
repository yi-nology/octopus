package app

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	oekitmetrics "github.com/oekit/metrics"
)

// 业务面投递指标（与 pkg/botplugin/wasm 的传输面 octopus_bot_call_* 互补：
// 那边看的是 WASM 调用，这边看的是「一次 job 投递」的业务结果与耗时）。
var (
	sendTotal = promauto.With(oekitmetrics.Registry).NewCounterVec(prometheus.CounterOpts{
		Name: "octopus_delivery_send_total",
		Help: "Delivery attempts by bot and result (success/failure)",
	}, []string{"bot", "result"})
	sendDuration = promauto.With(oekitmetrics.Registry).NewHistogramVec(prometheus.HistogramOpts{
		Name:    "octopus_delivery_send_duration_seconds",
		Help:    "Delivery attempt latency",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
	}, []string{"bot"})
)
