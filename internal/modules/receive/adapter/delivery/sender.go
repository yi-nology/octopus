// Package delivery 把 delivery 模块的出站队列适配为 receive sink 的 QuickSender。
package delivery

import (
	"context"

	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
)

type Sender struct {
	app *deliveryapp.App
}

func New(app *deliveryapp.App) *Sender { return &Sender{app: app} }

func (s *Sender) QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error {
	_, err := s.app.QuickEnqueue(ctx, ownerID, channelPublicID, content)
	return err
}
