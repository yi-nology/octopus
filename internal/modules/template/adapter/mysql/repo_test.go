package mysql

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/template/domain"
	"github.com/yi-nology/octopus/internal/modules/template/port"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

func newRepo(t *testing.T) *Repository {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	return NewRepository(db)
}

func newTemplate(publicID, owner, name, content string) *domain.Template {
	now := time.Now().UTC()
	return &domain.Template{
		PublicID: publicID, OwnerID: owner, Name: name, Content: content,
		Variables: []string{"name"}, Status: domain.StatusEnabled, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	}
}

func TestRepoCreateGetScope(t *testing.T) {
	repo := newRepo(t)
	tpl := newTemplate("01JT", "u1", "deploy", "hello {{.name}}")
	require.NoError(t, repo.Create(context.Background(), tpl))
	require.NotZero(t, tpl.ID)

	got, err := repo.GetByPublicID(context.Background(), "u1", "01JT")
	require.NoError(t, err)
	require.Equal(t, "deploy", got.Name)
	require.Equal(t, []string{"name"}, got.Variables)

	_, err = repo.GetByPublicID(context.Background(), "u2", "01JT")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestRepoDuplicateUpdateArchive(t *testing.T) {
	repo := newRepo(t)
	require.NoError(t, repo.Create(context.Background(), newTemplate("01JA", "u1", "same", "a")))
	err := repo.Create(context.Background(), newTemplate("01JB", "u1", "same", "b"))
	require.ErrorIs(t, err, domain.ErrNameConflict)

	tpl, err := repo.GetByPublicID(context.Background(), "u1", "01JA")
	require.NoError(t, err)
	require.NoError(t, tpl.Update("after", "d", "b", []string{"x"}, time.Now().UTC()))
	require.NoError(t, repo.Update(context.Background(), tpl))
	got, err := repo.GetByPublicID(context.Background(), "u1", "01JA")
	require.NoError(t, err)
	require.Equal(t, "after", got.Name)
	require.Equal(t, 2, got.Version)

	require.NoError(t, repo.Archive(context.Background(), "u1", "01JA"))
	got, err = repo.GetByPublicID(context.Background(), "u1", "01JA")
	require.NoError(t, err)
	require.Equal(t, domain.StatusArchived, got.Status)
}

func TestRepoList(t *testing.T) {
	repo := newRepo(t)
	require.NoError(t, repo.Create(context.Background(), newTemplate("01J1", "u1", "a", "x")))
	require.NoError(t, repo.Create(context.Background(), newTemplate("01J2", "u2", "b", "y")))
	rows, total, err := repo.List(context.Background(), port.ListFilter{OwnerID: "u1", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows, 1)
}

// 并发同名创建：唯一索引兜底，输者收 409 语义而非 500
func TestConcurrentDuplicateNameAll409(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	const racers = 8
	errs := make(chan error, racers)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < racers; i++ {
		go func(i int) {
			start.Wait()
			tpl := newTemplate(fmt.Sprintf("01RACE%02d", i), "u1", "race-tpl", "x")
			errs <- repo.Create(ctx, tpl)
		}(i)
	}
	start.Done()
	ok, conflict := 0, 0
	for i := 0; i < racers; i++ {
		if err := <-errs; err == nil {
			ok++
		} else if errors.Is(err, domain.ErrNameConflict) {
			conflict++
		} else {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	require.Equal(t, 1, ok, "exactly one winner")
	require.Equal(t, racers-1, conflict, "losers get name-conflict (409), never a raw 500")
}
