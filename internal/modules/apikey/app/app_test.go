package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/modules/apikey/domain"
)

type fakeRepo struct {
	byPub   map[string]*domain.APIKey
	touched []string
}

func newFakeRepo() *fakeRepo { return &fakeRepo{byPub: map[string]*domain.APIKey{}} }

func (f *fakeRepo) Create(_ context.Context, k *domain.APIKey) error {
	k.ID = uint64(len(f.byPub) + 1)
	f.byPub[k.PublicID] = k
	return nil
}
func (f *fakeRepo) Update(_ context.Context, k *domain.APIKey) error {
	f.byPub[k.PublicID] = k
	return nil
}
func (f *fakeRepo) GetByPublicID(_ context.Context, ownerID, publicID string) (*domain.APIKey, error) {
	k := f.byPub[publicID]
	if k == nil || (ownerID != "" && k.OwnerID != ownerID) {
		return nil, domain.ErrNotFound
	}
	return k, nil
}
func (f *fakeRepo) FindByPrefix(_ context.Context, prefix string) ([]*domain.APIKey, error) {
	var out []*domain.APIKey
	for _, k := range f.byPub {
		if k.KeyPrefix == prefix {
			out = append(out, k)
		}
	}
	return out, nil
}
func (f *fakeRepo) List(context.Context, string, bool, int, int) ([]*domain.APIKey, int64, error) {
	return nil, 0, nil
}
func (f *fakeRepo) Delete(_ context.Context, ownerID, publicID string) error {
	delete(f.byPub, publicID)
	return nil
}
func (f *fakeRepo) TouchLastUsed(_ context.Context, publicID string, now time.Time) error {
	f.touched = append(f.touched, publicID)
	return nil
}

func TestCreateAndAuthenticate(t *testing.T) {
	repo := newFakeRepo()
	a := New(repo, id.NewULID(), clock.System{})
	dto, raw, err := a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "ci"})
	require.NoError(t, err)
	require.True(t, dto.Enabled)
	require.Len(t, raw, len(domain.KeyPrefix)+32)

	auth, err := a.Authenticate(context.Background(), raw)
	require.NoError(t, err)
	require.Equal(t, "u1", auth.OwnerID)
	require.Equal(t, dto.ID, auth.PublicID)
	require.Equal(t, 60, auth.RateLimit) // 0 → 默认 60

	// 错 key（同前缀不同值）→ 401
	_, err = a.Authenticate(context.Background(), raw[:12]+"deadbeefdeadbeefdeadbeefdead")
	require.ErrorIs(t, err, domain.ErrInvalidKey)

	// 停用 → 401
	off := false
	_, err = a.Update(context.Background(), UpdateCommand{
		OwnerID: "u1", PublicID: dto.ID, Enabled: &off,
	})
	require.NoError(t, err)
	_, err = a.Authenticate(context.Background(), raw)
	require.ErrorIs(t, err, domain.ErrInvalidKey)
}

func TestTouchKeyThrottle(t *testing.T) {
	repo := newFakeRepo()
	a := New(repo, id.NewULID(), clock.System{})
	dto, _, _ := a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "k"})

	a.TouchKey(context.Background(), dto.ID)
	require.Len(t, repo.touched, 1)
	a.TouchKey(context.Background(), dto.ID) // 60s 内节流
	require.Len(t, repo.touched, 1)
}

func TestNameAndRateValidation(t *testing.T) {
	repo := newFakeRepo()
	a := New(repo, id.NewULID(), clock.System{})
	_, _, err := a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "   "})
	require.Error(t, err)
	_, _, err = a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "bad\r\nname"})
	require.Error(t, err)
	_, _, err = a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "k", RateLimitPerMin: -1})
	require.Error(t, err)

	dto, _, err := a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "  ci key  "})
	require.NoError(t, err)
	require.Equal(t, "ci key", dto.Name)
	bad := -5
	_, err = a.Update(context.Background(), UpdateCommand{OwnerID: "u1", PublicID: dto.ID, RateLimitPerMin: &bad})
	require.Error(t, err)
	tooBig := 60001
	_, err = a.Update(context.Background(), UpdateCommand{OwnerID: "u1", PublicID: dto.ID, RateLimitPerMin: &tooBig})
	require.Error(t, err)
}

func TestUpdateScopeAndRate(t *testing.T) {
	repo := newFakeRepo()
	a := New(repo, id.NewULID(), clock.System{})
	dto, _, _ := a.Create(context.Background(), CreateCommand{OwnerID: "u1", Name: "k"})
	rate := 120
	_, err := a.Update(context.Background(), UpdateCommand{
		OwnerID: "u2", PublicID: dto.ID, RateLimitPerMin: &rate,
	})
	require.ErrorIs(t, err, domain.ErrNotFound) // 他人不可改

	dto, err = a.Update(context.Background(), UpdateCommand{
		OwnerID: "u1", PublicID: dto.ID, RateLimitPerMin: &rate,
	})
	require.NoError(t, err)
	require.Equal(t, 120, dto.RateLimitPerMin)
}
