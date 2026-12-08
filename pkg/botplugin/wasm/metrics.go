package wasm

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	oekitmetrics "github.com/oekit/metrics"
)

var (
	botCalls = promauto.With(oekitmetrics.Registry).NewCounterVec(prometheus.CounterOpts{
		Name: "octopus_bot_call_total",
		Help: "WASM bot calls",
	}, []string{"bot", "op", "status"})
	botDuration = promauto.With(oekitmetrics.Registry).NewHistogramVec(prometheus.HistogramOpts{
		Name:    "octopus_bot_call_duration_seconds",
		Help:    "WASM bot call latency",
		Buckets: prometheus.DefBuckets,
	}, []string{"bot", "op"})
)
