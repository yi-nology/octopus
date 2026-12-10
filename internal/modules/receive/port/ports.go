package port

import (
	"context"

	"github.com/yi-nology/octopus-v2/pkg/botplugin"
	"github.com/yi-nology/octopus-v2/pkg/botplugin/wasm"
)

// Channel 是 receive manager 关心的通道快照（config 已合并解密后的 secret 字段）。
type Channel struct {
	PublicID string
	OwnerID  string
	Type     string
	Config   map[string]any
	// Version 变化（updated_at）视为配置变更，循环需重启。
	Version string
}

// ChannelSource 提供某 bot 类型下全部 enabled 通道（系统面，全 owner）。
type ChannelSource interface {
	ListReceiveChannels(ctx context.Context, typ string) ([]Channel, error)
}

// Host 是 WASM 宿主的最小依赖面（pkg/botplugin/wasm.Host 适配）。
type Host interface {
	Manifests() []botplugin.Manifest
	StartReceive(ctx context.Context, bot, instanceKey string, cfg map[string]any,
		opts wasm.ReceiveOptions,
		handler func(context.Context, []botplugin.InboundMessage)) (stop func(), err error)
}

// Handler 消费一批入站消息。
type Handler interface {
	HandleInbound(ctx context.Context, ch Channel, msgs []botplugin.InboundMessage)
}
