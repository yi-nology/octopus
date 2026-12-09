package worker

import (
	"context"
	"log/slog"
	"time"

	ingressapp "github.com/yi-nology/octopus-v2/internal/modules/ingress/app"
)

// EscalateWorker 工单升级巡检：30s 节奏（升级语义分钟级，2s tick 逐轮扫表是纯负担）。
type EscalateWorker struct {
	app      *ingressapp.App
	interval time.Duration
	limit    int
}

func NewEscalateWorker(a *ingressapp.App, interval time.Duration) *EscalateWorker {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &EscalateWorker{app: a, interval: interval, limit: 50}
}

func (w *EscalateWorker) Run(ctx context.Context) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			n, err := w.app.EscalateTick(ctx, time.Now().UTC(), w.limit)
			if err != nil {
				slog.Default().Error("escalate tick failed", "error", err)
				continue
			}
			if n > 0 {
				slog.Default().Info("escalated tickets", "count", n)
			}
		}
	}
}
