package worker

import (
	"context"
	"time"

	"github.com/oekit/logx"
	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/modules/delivery/app"
	"github.com/yi-nology/octopus/internal/modules/delivery/port"
	"github.com/yi-nology/octopus/internal/platform/config"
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
				logx.Error("outbox tick failed", "error", err)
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
	dueJobs.Set(float64(len(jobs)))
	var first error
	for _, j := range jobs {
		if err := ctx.Err(); err != nil {
			if first == nil {
				first = err
			}
			break
		}
		if err := w.processSafe(ctx, j.ID); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// processSafe 单个 job 的 panic 不得打崩整个 outbox worker（其余 job 继续处理）。
func (w *Worker) processSafe(ctx context.Context, id uint64) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logx.Error("outbox job panic recovered", "job_id", id, "panic", r)
		}
	}()
	return w.app.ProcessJob(ctx, id)
}
