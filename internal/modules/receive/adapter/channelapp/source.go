// Package channelapp 把 channel 模块的通道快照适配为 receive manager 的数据源。
package channelapp

import (
	"context"
	"time"

	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	"github.com/yi-nology/octopus-v2/internal/modules/receive/port"
)

type Source struct {
	app *channelapp.App
}

func New(app *channelapp.App) *Source { return &Source{app: app} }

var _ port.ChannelSource = (*Source)(nil)

func (s *Source) ListReceiveChannels(ctx context.Context, typ string) ([]port.Channel, error) {
	snaps, err := s.app.ListSnapshots(ctx, typ)
	if err != nil {
		return nil, err
	}
	out := make([]port.Channel, 0, len(snaps))
	for _, snap := range snaps {
		cfg := make(map[string]any, len(snap.Config)+len(snap.Secret))
		for k, v := range snap.Config {
			cfg[k] = v
		}
		for k, v := range snap.Secret {
			cfg[k] = v
		}
		out = append(out, port.Channel{
			PublicID: snap.PublicID,
			OwnerID:  snap.OwnerID,
			Type:     snap.Type,
			Config:   cfg,
			Version:  snap.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return out, nil
}
