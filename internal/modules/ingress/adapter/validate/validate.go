package validate

import (
	"context"
	"fmt"

	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	"github.com/yi-nology/octopus-v2/internal/modules/ingress/port"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
)

// Checker 保存期归属校验：目标通道与模板必须属于 ingest 归属人。
type Checker struct {
	channels  *channelapp.App
	templates *templateapp.App
}

func NewChecker(channels *channelapp.App, templates *templateapp.App) *Checker {
	return &Checker{channels: channels, templates: templates}
}

func (c *Checker) ValidateChannel(ctx context.Context, ownerID, publicID string) error {
	if _, err := c.channels.GetChannel(ctx, ownerID, publicID); err != nil {
		return fmt.Errorf("target channel %s not accessible: %w", publicID, err)
	}
	return nil
}

func (c *Checker) ValidateTemplate(ctx context.Context, ownerID, publicID string) error {
	if _, err := c.templates.GetTemplate(ctx, ownerID, publicID); err != nil {
		return fmt.Errorf("template %s not accessible: %w", publicID, err)
	}
	return nil
}

var _ port.OwnershipChecker = (*Checker)(nil)
