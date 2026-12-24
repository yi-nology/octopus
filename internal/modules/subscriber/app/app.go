package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/subscriber/domain"
	"github.com/yi-nology/octopus/internal/modules/subscriber/port"
)

const (
	maxChannels = 100
	maxSources  = 50
	maxListItem = 128
	maxUIDRunes = 128
)

// normalizeList trim、去空、去重并校验条目数与长度（控制字符拒绝）。
func normalizeList(in []string, maxItems int, field string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "\r\n\x00") {
			return nil, kerrors.New(kerrors.CodeInvalidArgument, field+" contains control characters")
		}
		if utf8.RuneCountInString(v) > maxListItem {
			return nil, kerrors.New(kerrors.CodeInvalidArgument, field+" item too long")
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
		if len(out) > maxItems {
			return nil, kerrors.New(kerrors.CodeInvalidArgument, field+" has too many items")
		}
	}
	return out, nil
}

func normalizeTarget(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "uid is required")
	}
	if utf8.RuneCountInString(target) > maxUIDRunes || strings.ContainsAny(target, "\r\n\x00") {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "invalid uid")
	}
	return target, nil
}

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
	target, err := normalizeTarget(target)
	if err != nil {
		return nil, err
	}
	channels, err := normalizeList(cmd.Channels, maxChannels, "channels")
	if err != nil {
		return nil, err
	}
	sources, err := normalizeList(cmd.Sources, maxSources, "sources")
	if err != nil {
		return nil, err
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
		UID: target, Channels: channels, Sources: sources,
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

// UpdateCommand PATCH 语义：指针 nil = 保持原值（显式 false/空列表才覆盖）。
type UpdateCommand struct {
	CallerUID     string
	CallerAdmin   bool
	TargetUID     string
	Channels      *[]string
	Sources       *[]string
	QuietStartMin *int
	QuietEndMin   *int
	Enabled       *bool
}

// Update 局部更新既有偏好：未传字段保持，非 admin 只能改自己（越权统一 404）。
func (a *App) Update(ctx context.Context, cmd UpdateCommand) (*PreferenceDTO, error) {
	target, err := normalizeTarget(cmd.TargetUID)
	if err != nil {
		return nil, err
	}
	if !cmd.CallerAdmin && target != cmd.CallerUID {
		return nil, domain.ErrNotFound
	}
	pref, err := a.repo.GetByUID(ctx, target)
	if err != nil {
		return nil, err
	}
	if cmd.Channels != nil {
		channels, err := normalizeList(*cmd.Channels, maxChannels, "channels")
		if err != nil {
			return nil, err
		}
		pref.Channels = channels
	}
	if cmd.Sources != nil {
		sources, err := normalizeList(*cmd.Sources, maxSources, "sources")
		if err != nil {
			return nil, err
		}
		pref.Sources = sources
	}
	if cmd.QuietStartMin != nil {
		pref.QuietStartMin = *cmd.QuietStartMin
	}
	if cmd.QuietEndMin != nil {
		pref.QuietEndMin = *cmd.QuietEndMin
	}
	if cmd.Enabled != nil {
		pref.Enabled = *cmd.Enabled
	}
	if err := validateWindow(pref.QuietStartMin, pref.QuietEndMin); err != nil {
		return nil, err
	}
	pref.UpdatedAt = a.clock.Now()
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
	seenUID := map[string]bool{}
	var out []string
	for _, uid := range subscriberUIDs {
		if uid == "" || seenUID[uid] {
			continue
		}
		seenUID[uid] = true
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
