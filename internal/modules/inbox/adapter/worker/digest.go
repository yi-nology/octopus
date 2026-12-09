package worker

import (
	"context"
	"log/slog"
	"time"

	inboxapp "github.com/yi-nology/octopus-v2/internal/modules/inbox/app"
)

// DigestWorker digest 巡检：hourly tick（digest 语义小时级窗口）。
type DigestWorker struct {
	app      *inboxapp.App
	interval time.Duration
	limit    int
}

func NewDigestWorker(a *inboxapp.App, interval time.Duration) *DigestWorker {
	if interval <= 0 {
		interval = time.Hour
	}
	return &DigestWorker{app: a, interval: interval, limit: 50}
}

func (w *DigestWorker) Run(ctx context.Context) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			n, err := w.app.DigestTick(ctx, time.Now().UTC(), w.limit)
			if err != nil {
				slog.Default().Error("digest tick failed", "error", err)
				continue
			}
			if n > 0 {
				slog.Default().Info("digests sent", "count", n)
			}
		}
	}
}
