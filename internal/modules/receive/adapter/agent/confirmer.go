// Package agent 把 agent 模块的会话确认适配为 receive sink 的 SessionConfirmer。
package agent

import (
	"context"
	"errors"

	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	agentdomain "github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
	receiveapp "github.com/yi-nology/octopus-v2/internal/modules/receive/app"
)

type Confirmer struct {
	app *agentapp.App
}

func New(app *agentapp.App) *Confirmer { return &Confirmer{app: app} }

func (c *Confirmer) Confirm(ctx context.Context, ownerID, publicID, action, reason, operator string) (string, error) {
	reply, err := c.app.Confirm(ctx, ownerID, publicID, agentdomain.ConfirmAction(action), reason, operator)
	if err != nil {
		if errors.Is(err, agentdomain.ErrNotFound) {
			return "", receiveapp.ErrSessionNotFound
		}
		return "", err
	}
	return reply, nil
}
