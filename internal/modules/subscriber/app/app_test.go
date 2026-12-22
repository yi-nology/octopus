package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/modules/subscriber/domain"
)

type fakeRepo struct{ byUID map[string]*domain.Preference }

func newFakeRepo() *fakeRepo { return &fakeRepo{byUID: map[string]*domain.Preference{}} }

func (f *fakeRepo) Upsert(_ context.Context, p *domain.Preference) error {
	f.byUID[p.UID] = p
	return nil
}
func (f *fakeRepo) GetByUID(_ context.Context, uid string) (*domain.Preference, error) {
	p := f.byUID[uid]
	if p == nil {
		return nil, domain.ErrNotFound
	}
	return p, nil
}
func (f *fakeRepo) Delete(_ context.Context, uid string) error {
	delete(f.byUID, uid)
	return nil
}
func (f *fakeRepo) List(context.Context, int, int) ([]*domain.Preference, int64, error) {
	return nil, 0, nil
}

func newApp(repo *fakeRepo) *App { return New(repo, clock.System{}) }

func TestUpsertKeepsEnabledUnlessExplicit(t *testing.T) {
	repo := newFakeRepo()
	a := newApp(repo)
	off := false
	_, err := a.Upsert(context.Background(), UpsertCommand{
		CallerUID: "u1", Channels: []string{"01JC"}, Enabled: &off,
	})
	require.NoError(t, err)
	require.False(t, repo.byUID["u1"].Enabled)

	// 更新未带 enabled → 保持 false
	dto, err := a.Upsert(context.Background(), UpsertCommand{
		CallerUID: "u1", Channels: []string{"01JC2"},
	})
	require.NoError(t, err)
	require.False(t, dto.Enabled)
	require.Equal(t, []string{"01JC2"}, dto.Channels)

	// 显式开启
	on := true
	dto, err = a.Upsert(context.Background(), UpsertCommand{
		CallerUID: "u1", Channels: []string{"01JC3"}, Enabled: &on,
	})
	require.NoError(t, err)
	require.True(t, dto.Enabled)
}

func TestUpsertScope(t *testing.T) {
	repo := newFakeRepo()
	a := newApp(repo)
	// 非 admin 代写他人 → 落到自己
	dto, err := a.Upsert(context.Background(), UpsertCommand{
		CallerUID: "u1", TargetUID: "victim", Channels: []string{"01JC"},
	})
	require.NoError(t, err)
	require.Equal(t, "u1", dto.UID)

	// admin 可代写
	dto, err = a.Upsert(context.Background(), UpsertCommand{
		CallerUID: "admin", CallerAdmin: true, TargetUID: "u2", Channels: []string{"01JC"},
	})
	require.NoError(t, err)
	require.Equal(t, "u2", dto.UID)

	// 非 admin 读他人 → 404 收敛
	_, err = a.Get(context.Background(), "u1", false, "u2")
	require.ErrorIs(t, err, domain.ErrNotFound)

	// 非 admin 删他人 → 404 收敛
	require.ErrorIs(t, a.Delete(context.Background(), "u1", false, "u2"), domain.ErrNotFound)
	require.NoError(t, a.Delete(context.Background(), "u2", false, "u2"))
}

func TestResolveMatrix(t *testing.T) {
	repo := newFakeRepo()
	a := newApp(repo)
	on := true
	off := false
	require.NoError(t, a.repo.Upsert(context.Background(), &domain.Preference{
		UID: "alice", Channels: []string{"C1", "C2"}, Enabled: true,
	}))
	require.NoError(t, a.repo.Upsert(context.Background(), &domain.Preference{
		UID: "bob", Channels: []string{"C2", "C3"}, Sources: []string{"prometheus"}, Enabled: true,
	}))
	require.NoError(t, a.repo.Upsert(context.Background(), &domain.Preference{
		UID: "carol", Channels: []string{"C4"}, Enabled: true,
		QuietStartMin: 0, QuietEndMin: 1440, // 全天免打扰
	}))
	require.NoError(t, a.repo.Upsert(context.Background(), &domain.Preference{
		UID: "dave", Channels: []string{"C5"}, Enabled: false,
	}))
	_ = on
	_ = off

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	// 合并去重：alice+bob@prometheus → C1,C2,C3
	got := a.Resolve(context.Background(), []string{"alice", "bob"}, "prometheus", "info", now)
	require.Equal(t, []string{"C1", "C2", "C3"}, got)

	// bob 来源不匹配
	got = a.Resolve(context.Background(), []string{"bob"}, "agent", "info", now)
	require.Empty(t, got)

	// carol 全天免打扰：非 urgent 跳过、urgent 直通
	got = a.Resolve(context.Background(), []string{"carol"}, "agent", "info", now)
	require.Empty(t, got)
	got = a.Resolve(context.Background(), []string{"carol"}, "agent", "urgent", now)
	require.Equal(t, []string{"C4"}, got)

	// 未知订阅人静默跳过
	got = a.Resolve(context.Background(), []string{"nobody"}, "agent", "info", now)
	require.Empty(t, got)
}

// 时区口径：quiet 窗口是墙钟分钟（前端 HH:MM），按配置时区而非 UTC 解释。
// 北京 22:00 = UTC 14:00；UTC 口径下同一瞬间 14:00 不在 [22:00,08:00) 内。
func TestResolveQuietWindowUsesConfiguredTimezone(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	repo := newFakeRepo()
	require.NoError(t, repo.Upsert(context.Background(), &domain.Preference{
		UID: "alice", Channels: []string{"C1"}, Enabled: true,
		QuietStartMin: 22 * 60, QuietEndMin: 8 * 60, // 22:00-08:00 北京墙钟
	}))

	utcEvening := time.Date(2026, 12, 9, 14, 30, 0, 0, time.UTC) // 北京 22:30
	utcMorning := time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC)   // 北京 10:00

	// UTC 口径：14:30 不在 22-08 窗口 → 放行（旧行为/默认）
	utcApp := newApp(repo)
	require.Equal(t, []string{"C1"}, utcApp.Resolve(context.Background(), []string{"alice"}, "agent", "info", utcEvening))
	// 北京口径：14:30 UTC = 北京 22:30 → 静默
	shApp := newApp(repo).WithLocation(shanghai)
	require.Empty(t, shApp.Resolve(context.Background(), []string{"alice"}, "agent", "info", utcEvening))
	// 北京 10:00 → 放行
	require.Equal(t, []string{"C1"}, shApp.Resolve(context.Background(), []string{"alice"}, "agent", "info", utcMorning))
	// urgent 直通不受时区影响
	require.Equal(t, []string{"C1"}, shApp.Resolve(context.Background(), []string{"alice"}, "agent", PriorityUrgent, utcEvening))
}
