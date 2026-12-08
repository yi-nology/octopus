package mysql

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/port"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

func newRepo(t *testing.T) *Repository {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	return NewRepository(db)
}

func newChannel(publicID, owner, name string) *domain.Channel {
	now := time.Now().UTC()
	return &domain.Channel{
		PublicID: publicID, OwnerID: owner, Name: name, Type: "webhook",
		Status: domain.StatusEnabled, Config: map[string]any{"url": "https://x"},
		CreatedAt: now, UpdatedAt: now,
	}
}

func TestRepoCreateGetScope(t *testing.T) {
	repo := newRepo(t)
	ch := newChannel("01JTEST", "u1", "ch")
	cred := &domain.Credential{Ciphertext: []byte("ct"), KeyVersion: "v1"}
	require.NoError(t, repo.Create(context.Background(), ch, cred))
	require.NotZero(t, ch.ID)

	got, err := repo.GetByPublicID(context.Background(), "u1", "01JTEST")
	require.NoError(t, err)
	require.Equal(t, "ch", got.Name)
	require.Equal(t, "https://x", got.Config["url"])

	_, err = repo.GetByPublicID(context.Background(), "u2", "01JTEST")
	require.ErrorIs(t, err, domain.ErrNotFound)

	stored, err := repo.GetCredential(context.Background(), ch.ID)
	require.NoError(t, err)
	require.Equal(t, []byte("ct"), stored.Ciphertext)
}

func TestRepoDuplicateNameAndList(t *testing.T) {
	repo := newRepo(t)
	require.NoError(t, repo.Create(context.Background(), newChannel("01J1", "u1", "same"), &domain.Credential{}))
	err := repo.Create(context.Background(), newChannel("01J2", "u1", "same"), &domain.Credential{})
	require.ErrorIs(t, err, domain.ErrNameConflict)

	require.NoError(t, repo.Create(context.Background(), newChannel("01J3", "u2", "same"), &domain.Credential{}))
	rows, total, err := repo.List(context.Background(), port.ListFilter{OwnerID: "u1", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows, 1)

	rows, total, err = repo.List(context.Background(), port.ListFilter{All: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, rows, 2)
}

func TestRepoUpdateArchive(t *testing.T) {
	repo := newRepo(t)
	ch := newChannel("01JU", "u1", "before")
	require.NoError(t, repo.Create(context.Background(), ch, &domain.Credential{Ciphertext: []byte("old"), KeyVersion: "v1"}))

	ch.Name = "after"
	ch.Config = map[string]any{"url": "https://y"}
	require.NoError(t, repo.Update(context.Background(), ch, &domain.Credential{Ciphertext: []byte("new"), KeyVersion: "v1"}))
	got, err := repo.GetByPublicID(context.Background(), "u1", "01JU")
	require.NoError(t, err)
	require.Equal(t, "after", got.Name)
	require.Equal(t, "https://y", got.Config["url"])

	require.NoError(t, repo.Archive(context.Background(), "u1", "01JU"))
	got, err = repo.GetByPublicID(context.Background(), "u1", "01JU")
	require.NoError(t, err)
	require.Equal(t, domain.StatusArchived, got.Status)
}
