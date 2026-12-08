package wasm

import (
	"context"

	"github.com/yi-nology/octopus-v2/internal/modules/delivery/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
	botwasm "github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

type Notifier struct {
	host *botwasm.Host
}

func NewNotifier(h *botwasm.Host) *Notifier { return &Notifier{host: h} }

func (n *Notifier) Send(ctx context.Context, bot string, config map[string]any, msg port.Message) (port.Result, error) {
	res, err := n.host.Send(ctx, bot, config, botplugin.Message{
		Content: msg.Content, Format: msg.Format, Metadata: msg.Metadata,
	})
	return port.Result{StatusCode: res.StatusCode, Body: res.Body, RetryAfter: res.RetryAfter}, err
}

var _ port.Notifier = (*Notifier)(nil)
