package delivery

import (
	"context"

	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/ingress/port"
)

// Deliverer 把 delivery.QuickEnqueue 适配成 ingress 的出站端口。
type Deliverer struct {
	app *deliveryapp.App
}

func NewDeliverer(a *deliveryapp.App) *Deliverer { return &Deliverer{app: a} }

func (d *Deliverer) QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error {
	_, err := d.app.QuickEnqueue(ctx, ownerID, channelPublicID, content)
	return err
}

var _ port.Deliverer = (*Deliverer)(nil)
