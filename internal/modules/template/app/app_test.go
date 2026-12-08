package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/modules/template/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/template/port"
)

type fakeRepo struct{ tpl *domain.Template }

func (f *fakeRepo) Create(_ context.Context, t *domain.Template) error        { f.tpl = t; return nil }
func (f *fakeRepo) Update(_ context.Context, t *domain.Template) error        { f.tpl = t; return nil }
func (f *fakeRepo) GetByID(context.Context, uint64) (*domain.Template, error) { return f.tpl, nil }
func (f *fakeRepo) GetByPublicID(_ context.Context, ownerID, _ string) (*domain.Template, error) {
	if f.tpl == nil || (ownerID != "" && f.tpl.OwnerID != ownerID) {
		return nil, domain.ErrNotFound
	}
	return f.tpl, nil
}
func (f *fakeRepo) List(context.Context, port.ListFilter) ([]*domain.Template, int64, error) {
	return []*domain.Template{f.tpl}, 1, nil
}
func (f *fakeRepo) Archive(context.Context, string, string) error {
	f.tpl.Status = domain.StatusArchived
	return nil
}

func newTpl() *domain.Template {
	now := time.Now().UTC()
	return &domain.Template{
		ID: 1, PublicID: "01JT", OwnerID: "u1", Name: "deploy",
		Content: "# {{.title}}\n{{.body}}", Variables: []string{"title", "body"},
		Status: domain.StatusEnabled, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
}

func TestRenderByID(t *testing.T) {
	repo := &fakeRepo{tpl: newTpl()}
	a := New(repo, id.NewULID(), clock.System{})
	out, err := a.RenderByID(context.Background(), "u1", "01JT", map[string]any{"title": "T", "body": "B"})
	require.NoError(t, err)
	require.Equal(t, "# T\nB", out)

	_, err = a.RenderByID(context.Background(), "u1", "01JT", map[string]any{"title": "T"})
	require.Error(t, err)
}

func TestRenderRejectsArchived(t *testing.T) {
	repo := &fakeRepo{tpl: newTpl()}
	repo.tpl.Status = domain.StatusArchived
	a := New(repo, id.NewULID(), clock.System{})
	_, err := a.RenderByID(context.Background(), "u1", "01JT", map[string]any{"title": "T", "body": "B"})
	require.Error(t, err)
}

func TestCreateAndUpdate(t *testing.T) {
	repo := &fakeRepo{}
	a := New(repo, id.NewULID(), clock.System{})
	dto, err := a.CreateTemplate(context.Background(), CreateTemplateCommand{
		OwnerID: "u1", Name: "t", Content: "hi {{.name}}", Variables: []string{"name"},
	})
	require.NoError(t, err)
	require.Equal(t, 1, dto.Version)

	dto, err = a.UpdateTemplate(context.Background(), UpdateTemplateCommand{
		OwnerID: "u1", PublicID: dto.ID, Name: "t2", Content: "bye {{.name}}", Variables: []string{"name"},
	})
	require.NoError(t, err)
	require.Equal(t, "t2", dto.Name)
	require.Equal(t, 2, dto.Version)
}
