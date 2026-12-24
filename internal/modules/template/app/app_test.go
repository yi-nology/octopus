package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/modules/template/domain"
	"github.com/yi-nology/octopus/internal/modules/template/port"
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

// 仅切换 visibility 不得空增 version 与 updated_at。
func TestVisibilityOnlyUpdateKeepsVersion(t *testing.T) {
	repo := &fakeRepo{tpl: newTpl()}
	a := New(repo, id.NewULID(), clock.System{})
	dto, err := a.UpdateTemplate(context.Background(), UpdateTemplateCommand{
		OwnerID: "u1", PublicID: "01JT", Visibility: "public",
	})
	require.NoError(t, err)
	require.Equal(t, "public", dto.Visibility)
	require.Equal(t, 1, dto.Version)

	// 回显同样字段也不空增版本
	dto, err = a.UpdateTemplate(context.Background(), UpdateTemplateCommand{
		OwnerID: "u1", PublicID: "01JT", Name: "deploy", Content: "# {{.title}}\n{{.body}}",
		Variables: []string{"title", "body"},
	})
	require.NoError(t, err)
	require.Equal(t, 1, dto.Version)
}

// 他人已归档的公开模板不得绕过市场列表（enabled-only）直接按 id 导入。
func TestImportFromMarketRejectsArchivedOtherOwner(t *testing.T) {
	repo := &fakeRepo{tpl: &domain.Template{
		ID: 1, PublicID: "01JA", OwnerID: "u2", Name: "old", Content: "hi",
		Status: domain.StatusArchived, Visibility: domain.VisibilityPublic,
	}}
	a := New(repo, id.NewULID(), clock.System{})
	_, err := a.ImportFromMarket(context.Background(), "u1", "01JA")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestPreviewRejectsAmplification(t *testing.T) {
	a := New(nil, id.NewULID(), clock.System{})
	ctx := context.Background()

	// 输出上限：小输入放大到 > 1MiB 输出 → 报错（不返回巨型响应）
	big := make([]any, 200)
	for i := range big {
		big[i] = strings.Repeat("x", 6000) // 200×6000=1.2MB > 1MiB cap
	}
	_, err := a.Preview(ctx, PreviewCommand{Content: `{{range .a}}{{.}}{{end}}`, Values: map[string]any{"a": big}})
	require.Error(t, err, "output over 1MiB must abort")
	require.Contains(t, err.Error(), "exceeds")

	// range 嵌套深度 > 3 → 400 语义
	deep := `{{range .a}}{{range .a}}{{range .a}}{{range .a}}x{{end}}{{end}}{{end}}{{end}}`
	_, err = a.Preview(ctx, PreviewCommand{Content: deep, Values: map[string]any{"a": []any{1}}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "range nesting")

	// 通过 {{define}} 子模板嵌套 range 也必须被守卫（只查主树可被绕过）
	defined := `{{define "x"}}{{range .a}}{{range .a}}{{range .a}}{{range .a}}x{{end}}{{end}}{{end}}{{end}}{{end}}{{template "x" .}}`
	_, err = a.Preview(ctx, PreviewCommand{Content: defined, Values: map[string]any{"a": []any{1}}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "range nesting")

	// 浅层 define 子模板仍正常渲染
	out, err := a.Preview(ctx, PreviewCommand{
		Content: `{{define "row"}}{{range .}}{{.}}{{end}}{{end}}{{template "row" .a}}`,
		Values:  map[string]any{"a": []any{"u", "v"}},
	})
	require.NoError(t, err)
	require.Equal(t, "uv", out)

	// 数组超 200 → 拒绝
	huge := make([]any, 201)
	_, err = a.Preview(ctx, PreviewCommand{Content: "{{.a}}", Values: map[string]any{"a": huge}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "array exceeds")

	// 正常预览不受影响（2 层 range）
	out, err = a.Preview(ctx, PreviewCommand{
		Content: `{{range .a}}{{range .b}}{{.}}-{{end}}{{end}}`,
		Values:  map[string]any{"a": []any{map[string]any{"b": []any{"ok1", "ok2"}}}},
	})
	require.NoError(t, err)
	require.Equal(t, "ok1-ok2-", out)
}
