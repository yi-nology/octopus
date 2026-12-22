package app

import (
	"context"
	"time"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/subscriber/domain"
	"github.com/yi-nology/octopus/internal/modules/subscriber/port"
)

// PriorityUrgent 无视免打扰窗口的优先级（与 agent 模块口径一致）。
const PriorityUrgent = "urgent"

type UpsertCommand struct {
	// CallerUID 操作人（X-Auth uid）；非 admin 只能写自己
	CallerUID     string
	CallerAdmin   bool
	TargetUID     string // admin 可代写；空 = 本人
	Channels      []string
	Sources       []string
	QuietStartMin int
	QuietEndMin   int
	// Enabled nil = 新建默认 true、更新保持原值
	Enabled *bool
}

type PreferenceDTO struct {
	UID           string    `json:"uid"`
	Channels      []string  `json:"channels"`
	Sources       []string  `json:"sources"`
	QuietStartMin int       `json:"quiet_start_min"`
	QuietEndMin   int       `json:"quiet_end_min"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type App struct {
	repo  port.PreferenceRepository
	clock clock.Clock
	loc   *time.Location // 墙钟口径（config timezone）；nil = UTC
}

func New(repo port.PreferenceRepository, clk clock.Clock) *App {
	return &App{repo: repo, clock: clk, loc: time.UTC}
}

// WithLocation 设定免打扰墙钟口径时区（启动装配，来自 config timezone）。
func (a *App) WithLocation(loc *time.Location) *App {
	if loc != nil {
		a.loc = loc
	}
	return a
}

func (a *App) Upsert(ctx context.Context, cmd UpsertCommand) (*PreferenceDTO, error) {
	target := cmd.TargetUID
	if !cmd.CallerAdmin {
		target = cmd.CallerUID
	}
	if target == "" {
		return nil, kerrors.New(kerrors.CodeInvalidArgument, "uid is required")
	}
	if err := validateWindow(cmd.QuietStartMin, cmd.QuietEndMin); err != nil {
		return nil, err
	}
	now := a.clock.Now()
	existing, err := a.repo.GetByUID(ctx, target)
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	pref := &domain.Preference{
		UID: target, Channels: cmd.Channels, Sources: cmd.Sources,
		QuietStartMin: cmd.QuietStartMin, QuietEndMin: cmd.QuietEndMin,
		Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	if existing != nil {
		pref.CreatedAt = existing.CreatedAt
		pref.Enabled = existing.Enabled // 更新未显式给 enabled 时保持原值
	}
	if cmd.Enabled != nil {
		pref.Enabled = *cmd.Enabled
	}
	if err := a.repo.Upsert(ctx, pref); err != nil {
		return nil, err
	}
	return toDTO(pref), nil
}

func (a *App) Get(ctx context.Context, callerUID string, callerAdmin bool, uid string) (*PreferenceDTO, error) {
	if !callerAdmin && uid != callerUID {
		return nil, domain.ErrNotFound // 不泄露他人偏好存在性
	}
	p, err := a.repo.GetByUID(ctx, uid)
	if err != nil {
		return nil, err
	}
	return toDTO(p), nil
}

func (a *App) List(ctx context.Context, callerUID string, callerAdmin bool, page pagination.Page) (pagination.Result[PreferenceDTO], error) {
	if !callerAdmin {
		p, err := a.repo.GetByUID(ctx, callerUID)
		if isNotFound(err) {
			return pagination.Result[PreferenceDTO]{
				Items:      []PreferenceDTO{},
				Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: 0},
			}, nil
		}
		if err != nil {
			return pagination.Result[PreferenceDTO]{}, err
		}
		return pagination.Result[PreferenceDTO]{
			Items:      []PreferenceDTO{*toDTO(p)},
			Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: 1},
		}, nil
	}
	rows, total, err := a.repo.List(ctx, page.Page, page.Size)
	if err != nil {
		return pagination.Result[PreferenceDTO]{}, err
	}
	items := make([]PreferenceDTO, 0, len(rows))
	for _, p := range rows {
		items = append(items, *toDTO(p))
	}
	return pagination.Result[PreferenceDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) Delete(ctx context.Context, callerUID string, callerAdmin bool, uid string) error {
	if !callerAdmin && uid != callerUID {
		return domain.ErrNotFound
	}
	return a.repo.Delete(ctx, uid)
}

// Resolve ingress SubscriberResolver：启用 → 来源过滤 → 免打扰（urgent 直通）→ 去重。
func (a *App) Resolve(ctx context.Context, subscriberUIDs []string, source, priority string, now time.Time) []string {
	seen := map[string]bool{}
	var out []string
	for _, uid := range subscriberUIDs {
		p, err := a.repo.GetByUID(ctx, uid)
		if err != nil || !p.Enabled {
			continue // 未知/停用订阅人静默跳过
		}
		if !p.SourceAllowed(source) {
			continue
		}
		// 免打扰窗口的分钟偏移是墙钟口径（前端按 HH:MM 填写）：把 UTC 基准的
		// now 转换到配置时区再比较，否则非 UTC 部署窗口整体偏移。
		if priority != PriorityUrgent && p.InQuietWindow(now.In(a.loc)) {
			continue
		}
		for _, ch := range p.Channels {
			if !seen[ch] {
				seen[ch] = true
				out = append(out, ch)
			}
		}
	}
	return out
}

func validateWindow(start, end int) error {
	if start < 0 || start >= 1440 || end < 0 || end >= 1440 {
		return kerrors.Wrap(kerrors.CodeInvalidArgument, "quiet window must be in [0,1440)", nil)
	}
	return nil
}

func isNotFound(err error) bool {
	return err != nil && kerrors.CodeOf(err) == kerrors.CodeNotFound
}

func toDTO(p *domain.Preference) *PreferenceDTO {
	channels := append([]string(nil), p.Channels...)
	sources := append([]string(nil), p.Sources...)
	return &PreferenceDTO{
		UID: p.UID, Channels: channels, Sources: sources,
		QuietStartMin: p.QuietStartMin, QuietEndMin: p.QuietEndMin, Enabled: p.Enabled,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}
