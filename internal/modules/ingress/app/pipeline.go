package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

// IngestResult 一次推入的处理结果。
type IngestResult struct {
	Accepted       bool   `json:"accepted"`
	Suppressed     bool   `json:"suppressed"`
	TicketPublicID string `json:"ticket_id,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	Delivered      int    `json:"delivered"`
	Reason         string `json:"reason,omitempty"`
}

// sessionContent agent 会话事件的渲染后处理：hook 追加提示行并登记会话。
// 返回最终内容与会话 public id（非会话事件原样返回）。
func (a *App) sessionContent(ctx context.Context, ownerID string, rule *domain.Rule, ev domain.Event,
	content string, now time.Time) (string, string) {
	if a.sessions == nil || ev.Source != "agent" || ev.Vars["sessionId"] == "" {
		return content, ""
	}
	final, sessionID, err := a.sessions.PrepareAgentNotification(ctx, ownerID, rule, ev, content, now)
	if err != nil {
		return content, ""
	}
	return final, sessionID
}

// loadIngest 免身份入口的公共前置：token 定位 + 启用检查（不存在/停用同语义，不暴露存在性）。
func (a *App) loadIngest(ctx context.Context, token string) (*domain.Ingest, error) {
	ing, err := a.ingests.GetByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if ing.Status != domain.IngestEnabled {
		return nil, domain.ErrNotFound
	}
	return ing, nil
}

// HandleIngest 通用入口：按 ingest.Source 选择解析器，解析后走统一路由管线。
func (a *App) HandleIngest(ctx context.Context, token, templateOverride string, body []byte) (*IngestResult, error) {
	ing, err := a.loadIngest(ctx, token)
	if err != nil {
		return nil, err
	}
	parser, ok := a.sources.Get(ing.Source)
	if !ok {
		return nil, kerrors.New(kerrors.CodeInternal, "no parser for source "+ing.Source)
	}
	ev, err := parser.Parse(body)
	if err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	return a.handleEvent(ctx, ing, ev, templateOverride)
}

// HandleEvent 方言入站（ntfy / Slack webhook 等）：传输层把方言翻译成统一 Event 后
// 走与 HandleIngest 完全相同的管线（规则/去重/工单/会话/收件箱）。
// ev.Fingerprint 为空时按 source/status/title/vars 兜底生成，去重窗口仍然可用。
func (a *App) HandleEvent(ctx context.Context, token, templateOverride string, ev domain.Event) (*IngestResult, error) {
	ing, err := a.loadIngest(ctx, token)
	if err != nil {
		return nil, err
	}
	if ev.Fingerprint == "" {
		ev.Fingerprint = fallbackFingerprint(ev)
	}
	return a.handleEvent(ctx, ing, ev, templateOverride)
}

// fallbackFingerprint 方言事件的确定性指纹（json.Marshal 对 map 键排序，同输入同指纹）。
func fallbackFingerprint(ev domain.Event) string {
	raw, _ := json.Marshal(struct {
		Source string            `json:"source"`
		Status string            `json:"status"`
		Title  string            `json:"title"`
		Vars   map[string]string `json:"vars"`
	}{ev.Source, string(ev.Status), ev.Title, ev.Vars})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (a *App) handleEvent(ctx context.Context, ing *domain.Ingest, ev domain.Event,
	templateOverride string) (*IngestResult, error) {
	now := a.clock.Now()
	vars := copyVars(ev.Vars)
	if ev.Fingerprint == "" {
		ev.Fingerprint = fallbackFingerprint(ev)
	}

	rule := domain.FirstMatchingRule(ing.Config.Rules, ev, vars)
	// dedup.group_by 必须看到 enrich 之后的变量，否则按映射值分组会退回原始值；
	// 静默判定仍在 rulePipeline 里用原始 vars（silence 先于 enrich 语义不变）。
	fingerprint := ev.Fingerprint
	if rule != nil && rule.Dedup != nil && len(rule.Dedup.GroupBy) > 0 {
		enriched := copyVars(vars)
		domain.ApplyEnrich(rule, enriched)
		fingerprint = domain.DedupFingerprint(rule.Dedup.GroupBy, enriched, ev.Fingerprint)
	}

	// resolved：按指纹关单后继续投递恢复通知
	if ev.Status == domain.StatusResolved {
		if tk, ferr := a.tickets.FindByFingerprint(ctx, ing.ID, fingerprint); ferr == nil && tk != nil &&
			tk.Status == domain.StatusFiring {
			_ = a.tickets.Resolve(ctx, tk.ID, now)
		}
	}

	if rule == nil {
		return a.defaultPipeline(ctx, ing, ev, vars, templateOverride, now)
	}
	return a.rulePipeline(ctx, ing, rule, ev, vars, templateOverride, fingerprint, now)
}

// defaultPipeline 隐式默认规则：severity 白名单 + ignore_resolved + 默认模板 + 静态目标。
func (a *App) defaultPipeline(ctx context.Context, ing *domain.Ingest, ev domain.Event,
	vars map[string]string, templateOverride string, now time.Time) (*IngestResult, error) {
	if ev.Status == domain.StatusResolved && ing.Config.IgnoreResolved {
		return &IngestResult{Reason: "resolved notification ignored by ingest config"}, nil
	}
	if !domain.MatchesSeverity(ing.Config.SeverityFilter, ev.Severity) {
		return &IngestResult{Reason: fmt.Sprintf("severity %q filtered by ingest config", ev.Severity)}, nil
	}
	if len(ing.Config.Targets) == 0 {
		return &IngestResult{Reason: "no target channels configured"}, nil
	}
	content, err := a.renderFor(ctx, ing.OwnerID, templateOverride, ing.Config.DefaultTemplateID, ev.DefaultTemplate, vars)
	if err != nil {
		return &IngestResult{Reason: "template render failed: " + err.Error()}, nil
	}
	content, sessionID := a.sessionContent(ctx, ing.OwnerID, nil, ev, content, now)
	delivered := a.deliverTo(ctx, ing.OwnerID, ing.Config.Targets, content)
	if delivered > 0 {
		a.recordInbox(ctx, ing.OwnerID, ev, content, now)
	}
	return &IngestResult{Accepted: delivered > 0, Delivered: delivered, SessionID: sessionID,
		Reason: deliveredReason(delivered, len(ing.Config.Targets))}, nil
}

// rulePipeline 声明式规则：silence → enrich → dedup → 条件动作 → 工单。
func (a *App) rulePipeline(ctx context.Context, ing *domain.Ingest, rule *domain.Rule, ev domain.Event,
	vars map[string]string, templateOverride, fingerprint string, now time.Time) (*IngestResult, error) {
	if domain.IsSilenced(rule, vars, now) {
		return &IngestResult{Reason: "notification silenced by routing rule"}, nil
	}
	domain.ApplyEnrich(rule, vars)

	// 去重窗口（仅 firing；resolved 已放行）
	if ev.Status == domain.StatusFiring && rule.Dedup != nil && rule.Dedup.WindowSeconds > 0 {
		ticket, err := a.tickets.FindByFingerprint(ctx, ing.ID, fingerprint)
		if err != nil {
			return nil, err
		}
		if ticket != nil && ticket.Status == domain.StatusFiring &&
			now.Sub(ticket.LastNotifiedAt) < time.Duration(rule.Dedup.WindowSeconds)*time.Second {
			_ = a.tickets.IncrementSuppressed(ctx, ticket.ID)
			return &IngestResult{
				Suppressed:     true,
				TicketPublicID: ticket.PublicID,
				Reason:         fmt.Sprintf("suppressed by dedup window (suppressed=%d)", ticket.SuppressedCount+1),
			}, nil
		}
		if ticket != nil && ticket.SuppressedCount > 0 {
			vars["suppressedCount"] = strconv.Itoa(ticket.SuppressedCount)
		}
	}

	// 条件动作渲染与投递
	delivered := 0
	resultSessionID := ""
	var firstContent string
	for i := range rule.Actions {
		action := &rule.Actions[i]
		if !domain.ActionApplicable(action, vars) {
			continue
		}
		if len(action.Channels) == 0 && len(action.Subscribers) == 0 {
			continue
		}
		// 先解析收件通道：无人可投时不要渲染/登记 agent 会话（避免悬空会话与无效写库）
		channels := a.resolveChannels(ctx, action, ev, vars, now)
		if len(channels) == 0 {
			continue
		}
		content, err := a.renderFor(ctx, ing.OwnerID, templateOverride, pickTemplateID(action.TemplateID, ing.Config.DefaultTemplateID), ev.DefaultTemplate, vars)
		if err != nil {
			// 单个动作渲染失败不阻断其余动作
			continue
		}
		content, sessID := a.sessionContent(ctx, ing.OwnerID, rule, ev, content, now)
		if sessID != "" && resultSessionID == "" {
			resultSessionID = sessID
		}
		if firstContent == "" {
			firstContent = content
		}
		delivered += a.deliverTo(ctx, ing.OwnerID, channels, content)
	}
	if delivered == 0 {
		return &IngestResult{Reason: "no routing action delivered"}, nil
	}
	a.recordInbox(ctx, ing.OwnerID, ev, firstContent, now)

	// 工单：dedup 与升级链共用工单
	if rule.Dedup != nil || rule.Escalate != nil {
		if ev.Status == domain.StatusFiring {
			ticketID, uerr := a.upsertTicket(ctx, ing, rule, ev, fingerprint, firstContent, now)
			if uerr == nil {
				return &IngestResult{Accepted: true, Delivered: delivered, TicketPublicID: ticketID, SessionID: resultSessionID}, nil
			}
			// 工单失败不否定已完成的投递
			return &IngestResult{Accepted: true, Delivered: delivered, SessionID: resultSessionID}, nil
		}
	}
	return &IngestResult{Accepted: true, Delivered: delivered, SessionID: resultSessionID}, nil
}

// upsertTicket 按 (ingest, fingerprint) 建单/续单，快照升级配置。
func (a *App) upsertTicket(ctx context.Context, ing *domain.Ingest, rule *domain.Rule,
	ev domain.Event, fingerprint, content string, now time.Time) (string, error) {
	existing, err := a.tickets.FindByFingerprint(ctx, ing.ID, fingerprint)
	if err != nil {
		return "", err
	}
	maxRepeats := 3
	escTargets := []string{}
	escAfter := 0
	if rule.Escalate != nil {
		escTargets = rule.Escalate.Channels
		escAfter = rule.Escalate.AfterMinutes
		if rule.Escalate.MaxRepeats > 0 {
			maxRepeats = rule.Escalate.MaxRepeats
		}
	}
	if existing == nil {
		ticket := &domain.Ticket{
			PublicID: a.ids.New(), OwnerID: ing.OwnerID, IngestID: ing.ID,
			Fingerprint: fingerprint, Source: ev.Source, Status: domain.StatusFiring,
			Severity: ev.Severity, Title: ev.Title, LastMessage: content,
			FirstSeenAt: now, LastNotifiedAt: now,
			EscalateTargets: escTargets, EscalateAfterMin: escAfter, EscalateMax: maxRepeats,
		}
		if err := a.tickets.Create(ctx, ticket); err != nil {
			return "", err
		}
		return ticket.PublicID, nil
	}
	wasResolved := existing.Status == domain.StatusResolved
	existing.Status = domain.StatusFiring
	existing.ResolvedAt = nil
	if wasResolved {
		// 恢复后再次触发是新的告警周期：重置升级/抑制计数
		existing.EscalatedCount = 0
		existing.LastEscalatedAt = nil
		existing.SuppressedCount = 0
	}
	existing.LastNotifiedAt = now
	existing.LastMessage = content
	existing.Severity = ev.Severity
	existing.Title = ev.Title
	existing.EscalateTargets = escTargets
	existing.EscalateAfterMin = escAfter
	existing.EscalateMax = maxRepeats
	if err := a.tickets.Update(ctx, existing); err != nil {
		return "", err
	}
	return existing.PublicID, nil
}

// renderFor 模板优先级：query 覆盖 > 规则/默认模板 > source 内置模板。
func (a *App) renderFor(ctx context.Context, ownerID, override, templateID, defaultTmpl string, vars map[string]string) (string, error) {
	id := firstNonEmpty(override, templateID)
	if id == "" {
		anyVars := toStringAny(vars)
		return a.renderer.RenderText(ctx, defaultTmpl, anyVars)
	}
	anyVars := toStringAny(vars)
	return a.renderer.RenderByID(ctx, ownerID, id, anyVars)
}

func (a *App) deliverTo(ctx context.Context, ownerID string, channels []string, content string) int {
	delivered := 0
	seen := make(map[string]bool, len(channels))
	for _, ch := range channels {
		if ch == "" || seen[ch] {
			continue // 目标/动作重复列出同一通道不得重复投递
		}
		seen[ch] = true
		if err := a.deliver.QuickEnqueue(ctx, ownerID, ch, content); err != nil {
			continue
		}
		delivered++
	}
	return delivered
}

// recordInbox 投递成功后落站内收件箱（fire-and-forget）。
func (a *App) recordInbox(ctx context.Context, ownerID string, ev domain.Event, content string, now time.Time) {
	if a.inbox == nil {
		return
	}
	a.inbox.Record(ctx, ownerID, ev, content, now)
}

// resolveChannels 动作目标通道：直连 channels ∪ 订阅人解析结果（去重）。
func (a *App) resolveChannels(ctx context.Context, action *domain.RuleAction, ev domain.Event,
	vars map[string]string, now time.Time) []string {
	out := append([]string(nil), action.Channels...)
	if len(action.Subscribers) == 0 || a.subscribers == nil {
		return out
	}
	seen := map[string]bool{}
	for _, ch := range out {
		seen[ch] = true
	}
	priority := firstNonEmpty(vars["priority"], ev.Severity)
	for _, ch := range a.subscribers.Resolve(ctx, action.Subscribers, ev.Source, priority, now) {
		if !seen[ch] {
			seen[ch] = true
			out = append(out, ch)
		}
	}
	return out
}

func pickTemplateID(actionTmpl, defaultTmpl string) string {
	if actionTmpl != "" {
		return actionTmpl
	}
	return defaultTmpl
}

func deliveredReason(delivered, targets int) string {
	if delivered == targets {
		return ""
	}
	return fmt.Sprintf("delivered %d/%d channels", delivered, targets)
}

func copyVars(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func toStringAny(in map[string]string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
