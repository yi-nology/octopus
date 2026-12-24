package app

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/channel/domain"
	"github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/pkg/botplugin"
)

type CreateChannelCommand struct {
	OwnerID string
	Name    string
	Type    string
	Config  map[string]any
}

type UpdateChannelCommand struct {
	OwnerID  string
	PublicID string
	Name     string
	Config   map[string]any
}

type ChannelDTO struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Status    string         `json:"status"`
	Config    map[string]any `json:"config"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type App struct {
	repo    port.Repository
	cipher  port.Cipher
	catalog port.BotCatalog
	ids     id.Generator
	clock   clock.Clock
}

func New(repo port.Repository, cipher port.Cipher, catalog port.BotCatalog, ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, cipher: cipher, catalog: catalog, ids: ids, clock: clk}
}

func (a *App) CreateChannel(ctx context.Context, cmd CreateChannelCommand) (*ChannelDTO, error) {
	m, ok := a.catalog.Get(cmd.Type)
	if !ok {
		return nil, domain.ErrTypeUnknown
	}
	if err := a.catalog.Validate(ctx, cmd.Type, cmd.Config); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeChannelConfigInvalid, err.Error(), err)
	}
	public, secret := splitConfig(cmd.Config, m.SecretFields)
	now := a.clock.Now()
	ch, err := domain.NewChannel(a.ids.New(), cmd.OwnerID, cmd.Name, cmd.Type, public, now)
	if err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	cred, err := a.encrypt(secret)
	if err != nil {
		return nil, err
	}
	if err := a.repo.Create(ctx, ch, cred); err != nil {
		return nil, err
	}
	return toDTO(ch, m, presentSecrets(cmd.Config, m.SecretFields)...), nil
}

func (a *App) UpdateChannel(ctx context.Context, cmd UpdateChannelCommand) (*ChannelDTO, error) {
	existing, err := a.repo.GetByPublicID(ctx, cmd.OwnerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	m, ok := a.catalog.Get(existing.Type)
	if !ok {
		return nil, domain.ErrTypeUnknown
	}
	name := cmd.Name
	if name == "" {
		name = existing.Name
	}
	cfg := map[string]any{}
	if cmd.Config == nil {
		for k, v := range existing.Config {
			cfg[k] = v
		}
	} else {
		for k, v := range cmd.Config {
			cfg[k] = v
		}
	}
	snap, err := a.GetSnapshot(ctx, cmd.OwnerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	for _, k := range m.SecretFields {
		if v, ok := cfg[k]; ok {
			if s, isStr := v.(string); isStr && s == "******" {
				if sv, exists := snap.Secret[k]; exists {
					cfg[k] = sv
				} else {
					// 列表可能对声明了但从未保存的可选密钥也回显掩码；不能把 nil 写给校验器
					delete(cfg, k)
				}
			}
			continue
		}
		if v, ok := snap.Secret[k]; ok {
			cfg[k] = v
		}
	}
	if err := a.catalog.Validate(ctx, existing.Type, cfg); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeChannelConfigInvalid, err.Error(), err)
	}
	public, secret := splitConfig(cfg, m.SecretFields)
	now := a.clock.Now()
	if err := existing.Update(name, public, now); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	cred, err := a.encrypt(secret)
	if err != nil {
		return nil, err
	}
	if err := a.repo.Update(ctx, existing, cred); err != nil {
		return nil, err
	}
	return toDTO(existing, m, presentSecrets(cfg, m.SecretFields)...), nil
}

func (a *App) GetChannel(ctx context.Context, ownerID, publicID string) (*ChannelDTO, error) {
	snap, err := a.GetSnapshot(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	m, ok := a.catalog.Get(snap.Type)
	if !ok {
		return nil, domain.ErrTypeUnknown
	}
	ch := &domain.Channel{
		ID: snap.ID, PublicID: snap.PublicID, OwnerID: snap.OwnerID, Name: snap.Name, Type: snap.Type,
		Status: domain.Status(snap.Status), Config: snap.Config,
		CreatedAt: snap.CreatedAt, UpdatedAt: snap.UpdatedAt,
	}
	return toDTO(ch, m, secretKeys(snap.Secret)...), nil
}

func (a *App) ListChannels(ctx context.Context, ownerID string, all bool, typ, status string, page pagination.Page) (pagination.Result[ChannelDTO], error) {
	rows, total, err := a.repo.List(ctx, port.ListFilter{
		OwnerID: ownerID, All: all, Type: typ, Status: status, Page: page.Page, PageSize: page.Size,
	})
	if err != nil {
		return pagination.Result[ChannelDTO]{}, err
	}
	items := make([]ChannelDTO, 0, len(rows))
	for _, ch := range rows {
		m, ok := a.catalog.Get(ch.Type)
		if !ok {
			// 下架/缺失插件的存量通道仍要可见可管理（否则列表数量与 total 不一致且无法发现）
			m = botplugin.Manifest{}
		}
		items = append(items, *toDTO(ch, m, m.SecretFields...))
	}
	return pagination.Result[ChannelDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) ArchiveChannel(ctx context.Context, ownerID, publicID string) error {
	return a.repo.Archive(ctx, ownerID, publicID)
}

func (a *App) TestChannel(ctx context.Context, ownerID, publicID string) error {
	snap, err := a.GetSnapshot(ctx, ownerID, publicID)
	if err != nil {
		return err
	}
	return a.catalog.Validate(ctx, snap.Type, merge(snap.Config, snap.Secret))
}

func (a *App) GetSnapshot(ctx context.Context, ownerID, publicID string) (*port.Snapshot, error) {
	ch, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	return a.snapshot(ctx, ch)
}

func (a *App) GetSnapshotByID(ctx context.Context, channelID uint64) (*port.Snapshot, error) {
	ch, err := a.repo.GetByID(ctx, channelID)
	if err != nil {
		return nil, err
	}
	return a.snapshot(ctx, ch)
}

// ListSnapshots 系统面只读：某类型的全部启用通道（全 owner，含解密 secret）。
// 仅供进程内后台组件（receive manager 等）使用，不经 HTTP 暴露。
func (a *App) ListSnapshots(ctx context.Context, typ string) ([]*port.Snapshot, error) {
	const pageSize = 200
	out := make([]*port.Snapshot, 0, pageSize)
	for page := 1; ; page++ {
		rows, total, err := a.repo.List(ctx, port.ListFilter{
			All: true, Type: typ, Status: string(domain.StatusEnabled), Page: page, PageSize: pageSize,
		})
		if err != nil {
			return nil, err
		}
		for _, ch := range rows {
			snap, err := a.snapshot(ctx, ch)
			if err != nil {
				return nil, err
			}
			out = append(out, snap)
		}
		if len(rows) == 0 || int64(page*pageSize) >= total {
			break
		}
	}
	return out, nil
}

func (a *App) snapshot(ctx context.Context, ch *domain.Channel) (*port.Snapshot, error) {
	cred, err := a.repo.GetCredential(ctx, ch.ID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	secret := map[string]any{}
	if cred != nil && len(cred.Ciphertext) > 0 {
		raw, err := a.cipher.Decrypt(cred.Ciphertext, cred.KeyVersion)
		if err != nil {
			return nil, kerrors.Wrap(kerrors.CodeCredentialDecryptFailed, "decrypt channel credential failed", err)
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &secret); err != nil {
				return nil, kerrors.Wrap(kerrors.CodeCredentialDecryptFailed, "decode channel credential failed", err)
			}
		}
	}
	return &port.Snapshot{
		ID: ch.ID, PublicID: ch.PublicID, OwnerID: ch.OwnerID, Name: ch.Name, Type: ch.Type, Status: string(ch.Status),
		Config: ch.Config, Secret: secret, CreatedAt: ch.CreatedAt, UpdatedAt: ch.UpdatedAt,
	}, nil
}

func (a *App) encrypt(secret map[string]any) (*domain.Credential, error) {
	raw, _ := json.Marshal(secret)
	ct, version, err := a.cipher.Encrypt(raw)
	if err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInternal, "encrypt credential failed", err)
	}
	return &domain.Credential{Ciphertext: ct, KeyVersion: version}, nil
}

func splitConfig(cfg map[string]any, secretFields []string) (map[string]any, map[string]any) {
	public, secret := map[string]any{}, map[string]any{}
	isSecret := map[string]bool{}
	for _, k := range secretFields {
		isSecret[k] = true
	}
	for k, v := range cfg {
		if isSecret[k] {
			secret[k] = v
		} else {
			public[k] = v
		}
	}
	return public, secret
}

func presentSecrets(cfg map[string]any, fields []string) []string {
	var out []string
	for _, k := range fields {
		if v, ok := cfg[k]; ok && v != nil && v != "" {
			out = append(out, k)
		}
	}
	return out
}

func secretKeys(secret map[string]any) []string {
	out := make([]string, 0, len(secret))
	for k := range secret {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func merge(public, secret map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range public {
		out[k] = v
	}
	for k, v := range secret {
		out[k] = v
	}
	return out
}

func toDTO(ch *domain.Channel, m botplugin.Manifest, secretPresent ...string) *ChannelDTO {
	cfg := map[string]any{}
	for k, v := range ch.Config {
		cfg[k] = v
	}
	for _, k := range secretPresent {
		cfg[k] = "******"
	}
	return &ChannelDTO{
		ID: ch.PublicID, Name: ch.Name, Type: ch.Type, Status: string(ch.Status),
		Config: cfg, CreatedAt: ch.CreatedAt, UpdatedAt: ch.UpdatedAt,
	}
}

var _ port.Reader = (*App)(nil)
