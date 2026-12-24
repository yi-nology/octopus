package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/channel/domain"
	"github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/pkg/botplugin"
)

type fakeRepo struct {
	ch   *domain.Channel
	cred *domain.Credential
}

func (f *fakeRepo) Create(_ context.Context, c *domain.Channel, cr *domain.Credential) error {
	f.ch, f.cred = c, cr
	return nil
}
func (f *fakeRepo) Update(_ context.Context, c *domain.Channel, cr *domain.Credential) error {
	f.ch, f.cred = c, cr
	return nil
}
func (f *fakeRepo) GetByID(context.Context, uint64) (*domain.Channel, error) { return f.ch, nil }
func (f *fakeRepo) GetByPublicID(_ context.Context, ownerID, _ string) (*domain.Channel, error) {
	if f.ch == nil || (ownerID != "" && f.ch.OwnerID != ownerID) {
		return nil, domain.ErrNotFound
	}
	return f.ch, nil
}
func (f *fakeRepo) List(context.Context, port.ListFilter) ([]*domain.Channel, int64, error) {
	if f.ch == nil {
		return nil, 0, nil
	}
	return []*domain.Channel{f.ch}, 1, nil
}
func (f *fakeRepo) Archive(_ context.Context, _, _ string) error {
	f.ch.Status = domain.StatusArchived
	return nil
}
func (f *fakeRepo) GetCredential(context.Context, uint64) (*domain.Credential, error) {
	return f.cred, nil
}

type fakeCipher struct{}

func (fakeCipher) Encrypt(p []byte) ([]byte, string, error) {
	return append([]byte("enc:"), p...), "v1", nil
}
func (fakeCipher) Decrypt(c []byte, _ string) ([]byte, error) { return c[4:], nil }

type fakeCatalog struct{ m botplugin.Manifest }

func (f fakeCatalog) List() []botplugin.Manifest { return []botplugin.Manifest{f.m} }
func (f fakeCatalog) Get(n string) (botplugin.Manifest, bool) {
	return f.m, n == f.m.Name
}
func (f fakeCatalog) Validate(_ context.Context, _ string, c map[string]any) error {
	return f.m.ValidateConfig(c)
}

func manifest() botplugin.Manifest {
	return botplugin.Manifest{
		APIVersion: botplugin.APIV1, ABIVersion: 1, Name: "webhook",
		Capabilities: botplugin.Capabilities{Send: true},
		Config: []botplugin.ConfigField{
			{Key: "url", Type: "string", Required: true},
			{Key: "secret", Type: "password"},
		},
		SecretFields: []string{"secret"},
	}
}

func newApp(repo *fakeRepo) *App {
	return New(repo, fakeCipher{}, fakeCatalog{m: manifest()}, id.NewULID(), clock.System{})
}

func TestCreateChannelSplitsSecret(t *testing.T) {
	repo := &fakeRepo{}
	a := newApp(repo)
	dto, err := a.CreateChannel(context.Background(), CreateChannelCommand{
		OwnerID: "u1", Name: "ch", Type: "webhook",
		Config: map[string]any{"url": "https://x", "secret": "s3"},
	})
	require.NoError(t, err)
	require.Equal(t, "******", dto.Config["secret"])
	require.NotContains(t, repo.ch.Config, "secret")
	var stored map[string]any
	require.NoError(t, json.Unmarshal(repo.cred.Ciphertext[4:], &stored))
	require.Equal(t, "s3", stored["secret"])
}

func TestUpdateChannelPreservesMaskedSecret(t *testing.T) {
	repo := &fakeRepo{
		ch: &domain.Channel{
			ID: 1, PublicID: "01J", OwnerID: "u1", Name: "ch", Type: "webhook",
			Status: domain.StatusEnabled, Config: map[string]any{"url": "https://x"},
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		},
		cred: &domain.Credential{Ciphertext: []byte(`enc:{"secret":"s3"}`), KeyVersion: "v1"},
	}
	a := newApp(repo)
	dto, err := a.UpdateChannel(context.Background(), UpdateChannelCommand{
		OwnerID: "u1", PublicID: "01J", Name: "ch2",
		Config: map[string]any{"url": "https://y", "secret": "******"},
	})
	require.NoError(t, err)
	require.Equal(t, "ch2", dto.Name)
	require.Equal(t, "******", dto.Config["secret"])
	require.Equal(t, "https://y", repo.ch.Config["url"])
	var stored map[string]any
	require.NoError(t, json.Unmarshal(repo.cred.Ciphertext[4:], &stored))
	require.Equal(t, "s3", stored["secret"])
}

func TestSnapshotAndTestChannel(t *testing.T) {
	repo := &fakeRepo{
		ch: &domain.Channel{
			ID: 1, PublicID: "01J", OwnerID: "u1", Name: "ch", Type: "webhook",
			Status: domain.StatusEnabled, Config: map[string]any{"url": "https://x"},
		},
		cred: &domain.Credential{Ciphertext: []byte(`enc:{"secret":"s3"}`), KeyVersion: "v1"},
	}
	a := newApp(repo)
	snap, err := a.GetSnapshot(context.Background(), "u1", "01J")
	require.NoError(t, err)
	require.Equal(t, "s3", snap.Secret["secret"])
	require.Equal(t, "https://x", snap.Config["url"])
	require.NoError(t, a.TestChannel(context.Background(), "u1", "01J"))
}

// 可选密钥从未配置时，客户端照列表掩码回传 ****** 不得把 nil 塞进校验器。
func TestUpdateMaskedOptionalSecretAbsentIsIgnored(t *testing.T) {
	repo := &fakeRepo{
		ch: &domain.Channel{
			ID: 1, PublicID: "01J", OwnerID: "u1", Name: "ch", Type: "webhook",
			Status: domain.StatusEnabled, Config: map[string]any{"url": "https://x"},
		},
		cred: &domain.Credential{Ciphertext: []byte(`enc:{}`), KeyVersion: "v1"},
	}
	a := newApp(repo)
	dto, err := a.UpdateChannel(context.Background(), UpdateChannelCommand{
		OwnerID: "u1", PublicID: "01J", Name: "ch2",
		Config: map[string]any{"url": "https://y", "secret": "******"},
	})
	require.NoError(t, err)
	require.NotContains(t, dto.Config, "secret")
	require.Equal(t, "https://y", repo.ch.Config["url"])
}

// 已下架插件类型的存量通道不得从列表消失（total 与 items 一致）。
func TestListChannelsKeepsUnknownType(t *testing.T) {
	repo := &fakeRepo{
		ch: &domain.Channel{
			ID: 1, PublicID: "01J", OwnerID: "u1", Name: "legacy", Type: "removed_bot",
			Status: domain.StatusEnabled, Config: map[string]any{"url": "https://x"},
		},
	}
	a := newApp(repo)
	res, err := a.ListChannels(context.Background(), "u1", false, "", "", pagination.New(1, 20))
	require.NoError(t, err)
	require.Equal(t, int64(1), res.Pagination.Total)
	require.Len(t, res.Items, 1)
	require.Equal(t, "legacy", res.Items[0].Name)
}

func TestUnknownTypeRejected(t *testing.T) {
	repo := &fakeRepo{}
	a := newApp(repo)
	_, err := a.CreateChannel(context.Background(), CreateChannelCommand{OwnerID: "u1", Name: "x", Type: "nope"})
	require.ErrorIs(t, err, domain.ErrTypeUnknown)
}
