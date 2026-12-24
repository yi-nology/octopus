package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/oekit/logx"
	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/inbox/domain"
	"github.com/yi-nology/octopus/internal/modules/inbox/port"
	ingressdomain "github.com/yi-nology/octopus/internal/modules/ingress/domain"
	ingressport "github.com/yi-nology/octopus/internal/modules/ingress/port"
	templateport "github.com/yi-nology/octopus/internal/modules/template/port"
)

// DefaultDigestTemplate 默认摘要模板（绑定模板为空时使用）。
const DefaultDigestTemplate = `📬 摘要（近 {{.digestWindow}}h）

{{.digestItems}}
共 {{.digestCount}} 条。`

type App struct {
	items    port.ItemRepository
	digests  port.DigestConfigRepository
	renderer templateport.Renderer
	deliver  port.Deliverer
	ids      id.Generator
	clock    clock.Clock
}

func New(items port.ItemRepository, digests port.DigestConfigRepository,
	renderer templateport.Renderer, deliver port.Deliverer, ids id.Generator, clk clock.Clock) *App {
	return &App{items: items, digests: digests, renderer: renderer, deliver: deliver, ids: ids, clock: clk}
}

var _ ingressport.InboxRecorder = (*App)(nil)

// Record ingress hook：每条实际投递的入站事件落一条收件箱（fire-and-forget）。
const maxInboxContentRunes = 8192

func (a *App) Record(ctx context.Context, ownerID string, ev ingressdomain.Event, content string, now time.Time) {
	priority := truncateRunes(firstNonEmpty(ev.Vars["priority"], ev.Severity, "info"), 16)
	item := &domain.Item{
		PublicID: a.ids.New(), OwnerID: ownerID, Source: ev.Source,
		Priority: priority, Title: truncateRunes(ev.Title, 256),
		Content: truncateRunes(content, maxInboxContentRunes), CreatedAt: now,
	}
	if err := a.items.Create(ctx, item); err != nil {
		logx.Warn("inbox record failed", "owner", ownerID, "error", err)
	}
}

type ItemDTO struct {
	ID        string     `json:"id"`
	Source    string     `json:"source"`
	Priority  string     `json:"priority"`
	Title     string     `json:"title,omitempty"`
	Content   string     `json:"content"`
	ReadAt    *time.Time `json:"read_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type ListResult struct {
	Items       []ItemDTO       `json:"items"`
	Pagination  pagination.Meta `json:"pagination"`
	UnreadCount int64           `json:"unread_count"`
}

func (a *App) List(ctx context.Context, ownerID string, unreadOnly bool, source, priority string, page pagination.Page) (*ListResult, error) {
	rows, total, err := a.items.List(ctx, port.ItemFilter{
		OwnerID: ownerID, UnreadOnly: unreadOnly, Source: source, Priority: priority,
		Page: page.Page, PageSize: page.Size,
	})
	if err != nil {
		return nil, err
	}
	unread, err := a.items.UnreadCount(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	items := make([]ItemDTO, 0, len(rows))
	for _, it := range rows {
		items = append(items, toItemDTO(it))
	}
	return &ListResult{
		Items:       items,
		Pagination:  pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
		UnreadCount: unread,
	}, nil
}

// Read ids 或 all=true；返回实际标记条数。ids 去重并限制单次条数。
func (a *App) Read(ctx context.Context, ownerID string, ids []string, all bool) (int64, error) {
	if !all {
		if len(ids) > 1000 {
			return 0, kerrors.New(kerrors.CodeInvalidArgument, "too many ids (max 1000)")
		}
		seen := make(map[string]bool, len(ids))
		clean := make([]string, 0, len(ids))
		for _, raw := range ids {
			id := strings.TrimSpace(raw)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			clean = append(clean, id)
		}
		ids = clean
	}
	return a.items.Read(ctx, ownerID, ids, all, a.clock.Now())
}

func (a *App) UnreadCount(ctx context.Context, ownerID string) (int64, error) {
	return a.items.UnreadCount(ctx, ownerID)
}

// ------- digest -------

type DigestConfigDTO struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	ChannelID    string     `json:"channel_id"`
	TemplateID   string     `json:"template_id,omitempty"`
	WindowHours  int        `json:"window_hours"`
	Enabled      bool       `json:"enabled"`
	LastDigestAt *time.Time `json:"last_digest_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type UpsertDigestCommand struct {
	OwnerID     string
	PublicID    string // 更新时必填
	Name        string
	ChannelID   string
	TemplateID  string
	WindowHours int
	Enabled     *bool
}

func (a *App) CreateDigest(ctx context.Context, cmd UpsertDigestCommand) (*DigestConfigDTO, error) {
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.ChannelID = strings.TrimSpace(cmd.ChannelID)
	cmd.TemplateID = strings.TrimSpace(cmd.TemplateID)
	if err := validateDigest(cmd.Name, cmd.ChannelID, cmd.WindowHours); err != nil {
		return nil, err
	}
	now := a.clock.Now()
	c := &domain.DigestConfig{
		PublicID: a.ids.New(), OwnerID: cmd.OwnerID, Name: cmd.Name,
		ChannelID: cmd.ChannelID, TemplateID: cmd.TemplateID,
		WindowHours: cmd.WindowHours, Enabled: boolOrDefault(cmd.Enabled, true),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := a.digests.Create(ctx, c); err != nil {
		return nil, err
	}
	return toDigestDTO(c), nil
}

// UpdateDigestCommand PATCH 语义：指针 nil = 保持原值（显式空串/false 才覆盖）。
type UpdateDigestCommand struct {
	OwnerID     string
	PublicID    string
	Name        *string
	ChannelID   *string
	TemplateID  *string
	WindowHours *int
	Enabled     *bool
}

func (a *App) UpdateDigest(ctx context.Context, ownerID string, cmd UpdateDigestCommand) (*DigestConfigDTO, error) {
	c, err := a.digests.GetByPublicID(ctx, ownerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	if cmd.Name != nil {
		c.Name = strings.TrimSpace(*cmd.Name)
	}
	if cmd.ChannelID != nil {
		c.ChannelID = strings.TrimSpace(*cmd.ChannelID)
	}
	if cmd.TemplateID != nil {
		c.TemplateID = strings.TrimSpace(*cmd.TemplateID)
	}
	if cmd.WindowHours != nil {
		c.WindowHours = *cmd.WindowHours
	}
	if cmd.Enabled != nil {
		c.Enabled = *cmd.Enabled
	}
	if err := validateDigest(c.Name, c.ChannelID, c.WindowHours); err != nil {
		return nil, err
	}
	c.UpdatedAt = a.clock.Now()
	if err := a.digests.Update(ctx, c); err != nil {
		return nil, err
	}
	return toDigestDTO(c), nil
}

func (a *App) GetDigest(ctx context.Context, ownerID, publicID string) (*DigestConfigDTO, error) {
	c, err := a.digests.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	return toDigestDTO(c), nil
}

func (a *App) ListDigests(ctx context.Context, ownerID string, all bool, page pagination.Page) (pagination.Result[DigestConfigDTO], error) {
	rows, total, err := a.digests.List(ctx, ownerID, all, page.Page, page.Size)
	if err != nil {
		return pagination.Result[DigestConfigDTO]{}, err
	}
	items := make([]DigestConfigDTO, 0, len(rows))
	for _, c := range rows {
		items = append(items, *toDigestDTO(c))
	}
	return pagination.Result[DigestConfigDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) DeleteDigest(ctx context.Context, ownerID, publicID string) error {
	return a.digests.Delete(ctx, ownerID, publicID)
}

// digestBatchLimit 单次 digest 聚合上限；超过时保留水位，下个 tick 继续消化余量，
// 否则 MarkRun 会把截断在批次外的 inbox 行永久跳过（digested_at 恒 NULL 且低于新 cutoff）。
const digestBatchLimit = 1000

// DigestTick digest 巡检：到期 config 聚合未消化 inbox 发送并标记；空跑跳过。
func (a *App) DigestTick(ctx context.Context, now time.Time, limit int) (int, error) {
	due, err := a.digests.DueConfigs(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, c := range due {
		cutoff := c.Cutoff(now)
		rows, err := a.items.Undigested(ctx, c.OwnerID, cutoff, digestBatchLimit)
		if err != nil {
			logx.Warn("digest load failed", "config", c.PublicID, "error", err)
			continue
		}
		if len(rows) == 0 {
			// 空跑也推进水位，避免零值 config 每 tick 空扫
			if err := a.digests.MarkRun(ctx, c.ID, now); err != nil {
				logx.Warn("digest watermark update failed", "config", c.PublicID, "error", err)
			}
			continue
		}
		truncated := len(rows) >= digestBatchLimit
		content := a.renderDigest(ctx, c.OwnerID, c.TemplateID, rows, c.WindowHours)
		if err := a.deliver.QuickEnqueue(ctx, c.OwnerID, c.ChannelID, content); err != nil {
			// 发送失败不标记：下轮重聚合
			logx.Warn("digest send failed", "config", c.PublicID, "error", err)
			continue
		}
		ids := make([]uint64, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		if err := a.items.MarkDigested(ctx, c.OwnerID, ids, now); err != nil {
			logx.Warn("digest mark failed", "config", c.PublicID, "error", err)
			continue
		}
		if truncated {
			logx.Warn("digest batch truncated; keeping watermark for next tick",
				"config", c.PublicID, "batch", len(rows))
		} else if err := a.digests.MarkRun(ctx, c.ID, now); err != nil {
			logx.Warn("digest watermark update failed", "config", c.PublicID, "error", err)
		}
		sent++
	}
	return sent, nil
}

func (a *App) renderDigest(ctx context.Context, ownerID, templateID string, rows []*domain.Item, windowHours int) string {
	shown := rows
	if len(shown) > 50 {
		shown = shown[:50]
	}
	var b strings.Builder
	for i, r := range shown {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("- [%s] %s", r.Source, r.Title))
		if r.Title == "" {
			b.WriteString(firstLine(r.Content))
		}
	}
	extra := len(rows) - len(shown)
	if extra > 0 {
		b.WriteString(fmt.Sprintf("\n（另有 %d 条）", extra))
	}
	vars := map[string]any{
		"digestCount":  fmt.Sprintf("%d", len(rows)),
		"digestWindow": fmt.Sprintf("%d", windowHours),
		"digestItems":  b.String(),
	}
	if templateID == "" {
		out, err := a.renderer.RenderText(ctx, DefaultDigestTemplate, vars)
		if err != nil {
			return fmt.Sprintf("📬 摘要（近 %dh）\n\n%s\n共 %d 条。", windowHours, b.String(), len(rows))
		}
		return out
	}
	out, err := a.renderer.RenderByID(ctx, ownerID, templateID, vars)
	if err != nil {
		logx.Warn("digest template render failed, fallback", "template", templateID, "error", err)
		return fmt.Sprintf("📬 摘要（近 %dh）\n\n%s\n共 %d 条。", windowHours, b.String(), len(rows))
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func boolOrDefault(v *bool, d bool) bool {
	if v != nil {
		return *v
	}
	return d
}

// truncateRunes 按字符数截断（列宽是 varchar 字符数；不破坏 UTF-8）。
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

const maxDigestWindowHours = 24 * 365

func validateDigest(name, channelID string, windowHours int) error {
	if name == "" {
		return kerrors.Wrap(kerrors.CodeInvalidArgument, "name is required", nil)
	}
	if len([]rune(name)) > 128 || strings.ContainsAny(name, "\r\n\x00") {
		return kerrors.Wrap(kerrors.CodeInvalidArgument, "invalid name", nil)
	}
	if channelID == "" {
		return kerrors.Wrap(kerrors.CodeInvalidArgument, "channel_id is required", nil)
	}
	if windowHours <= 0 {
		return kerrors.Wrap(kerrors.CodeInvalidArgument, "window_hours must be > 0", nil)
	}
	if windowHours > maxDigestWindowHours {
		return kerrors.Wrap(kerrors.CodeInvalidArgument, "window_hours too large", nil)
	}
	return nil
}

func toItemDTO(i *domain.Item) ItemDTO {
	return ItemDTO{
		ID: i.PublicID, Source: i.Source, Priority: i.Priority, Title: i.Title,
		Content: i.Content, ReadAt: i.ReadAt, CreatedAt: i.CreatedAt,
	}
}

func toDigestDTO(c *domain.DigestConfig) *DigestConfigDTO {
	return &DigestConfigDTO{
		ID: c.PublicID, Name: c.Name, ChannelID: c.ChannelID, TemplateID: c.TemplateID,
		WindowHours: c.WindowHours, Enabled: c.Enabled, LastDigestAt: c.LastDigestAt,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}
