package worker

import (
	"context"
	"log/slog"
	"time"

	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
)

// ReminderWorker 待确认会话提醒巡检：30s 节奏。
type ReminderWorker struct {
	app      *agentapp.App
	interval time.Duration
	limit    int
}

func NewReminderWorker(a *agentapp.App, interval time.Duration) *ReminderWorker {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &ReminderWorker{app: a, interval: interval, limit: 50}
}

func (w *ReminderWorker) Run(ctx context.Context) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			n, err := w.app.EscalateTick(ctx, time.Now().UTC(), w.limit)
			if err != nil {
				slog.Default().Error("agent reminder tick failed", "error", err)
				continue
			}
			if n > 0 {
				slog.Default().Info("agent reminders sent", "count", n)
			}
		}
	}
}
