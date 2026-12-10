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
	receiveCalls = promauto.With(oekitmetrics.Registry).NewCounterVec(prometheus.CounterOpts{
		Name: "octopus_bot_receive_total",
		Help: "WASM bot receive polls",
	}, []string{"bot", "status"})
	receiveMessages = promauto.With(oekitmetrics.Registry).NewCounter(prometheus.CounterOpts{
		Name: "octopus_bot_receive_messages_total",
		Help: "Inbound messages delivered by WASM bots",
	})
)
