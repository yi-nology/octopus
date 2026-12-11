package wasm

import (
	"context"

	"github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/pkg/botplugin"
	botwasm "github.com/yi-nology/octopus/pkg/botplugin/wasm"
)

type Catalog struct {
	host *botwasm.Host
}

func NewCatalog(h *botwasm.Host) *Catalog { return &Catalog{host: h} }

func (c *Catalog) List() []botplugin.Manifest { return c.host.Manifests() }

func (c *Catalog) Get(name string) (botplugin.Manifest, bool) { return c.host.Manifest(name) }

func (c *Catalog) Validate(ctx context.Context, name string, cfg map[string]any) error {
	return c.host.Validate(ctx, name, cfg)
}

var _ port.BotCatalog = (*Catalog)(nil)
