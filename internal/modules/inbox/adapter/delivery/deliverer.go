package delivery

import (
	"context"

	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/inbox/port"
)

// Deliverer 复用 delivery.QuickEnqueue 作为 digest 出站。
type Deliverer struct {
	app *deliveryapp.App
}

func NewDeliverer(a *deliveryapp.App) *Deliverer { return &Deliverer{app: a} }

func (d *Deliverer) QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error {
	_, err := d.app.QuickEnqueue(ctx, ownerID, channelPublicID, content)
	return err
}

var _ port.Deliverer = (*Deliverer)(nil)
