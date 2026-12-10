// Package inbox 把 inbox 模块的落箱能力适配为 receive sink 的 InboxRecorder。
package inbox

import (
	"context"
	"time"

	inboxapp "github.com/yi-nology/octopus-v2/internal/modules/inbox/app"
	ingressdomain "github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

type Recorder struct {
	app *inboxapp.App
}

func New(app *inboxapp.App) *Recorder { return &Recorder{app: app} }

func (r *Recorder) Record(ctx context.Context, ownerID, source, title, content string, now time.Time) {
	r.app.Record(ctx, ownerID, ingressdomain.Event{Source: source, Title: title}, content, now)
}
