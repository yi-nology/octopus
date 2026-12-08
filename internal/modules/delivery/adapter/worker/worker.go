package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/port"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

type Worker struct {
	app      *app.App
	jobs     port.JobRepository
	interval time.Duration
	stale    time.Duration
	batch    int
	clock    clock.Clock
}

func New(a *app.App, jobs port.JobRepository, cfg config.OutboxConfig, clk clock.Clock) *Worker {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 20
	}
	if cfg.StaleAfter <= 0 {
		cfg.StaleAfter = 5 * time.Minute
	}
	if cfg.Interval <= 0 {
		cfg.Interval = time.Second
	}
	return &Worker{app: a, jobs: jobs, interval: cfg.Interval, stale: cfg.StaleAfter, batch: cfg.BatchSize, clock: clk}
}

func (w *Worker) Run(ctx context.Context) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if err := w.Tick(ctx); err != nil {
				slog.Default().Error("outbox tick failed", "error", err)
			}
		}
	}
}

func (w *Worker) Tick(ctx context.Context) error {
	now := w.clock.Now()
	if _, err := w.jobs.RequeueStale(ctx, now.Add(-w.stale)); err != nil {
		return err
	}
	jobs, err := w.jobs.ClaimNext(ctx, w.batch, now)
	if err != nil {
		return err
	}
	var first error
	for _, j := range jobs {
		if err := w.app.ProcessJob(ctx, j.ID); err != nil && first == nil {
			first = err
		}
	}
	return first
}
