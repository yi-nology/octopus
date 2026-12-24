package app

import (
	"context"
	"fmt"
	"time"

	"github.com/oekit/logx"
	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/agent/domain"
	"github.com/yi-nology/octopus/internal/modules/agent/port"
	ingressdomain "github.com/yi-nology/octopus/internal/modules/ingress/domain"
	ingressport "github.com/yi-nology/octopus/internal/modules/ingress/port"
)

// App agent 会话应用服务：ingress hook（通知预处理）、HTTP 确认、提醒巡检。
type App struct {
	repo   port.SessionRepository
	sender port.ReminderSender
	ids    id.Generator
	clock  clock.Clock
}

func New(repo port.SessionRepository, sender port.ReminderSender, ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, sender: sender, ids: ids, clock: clk}
}

var _ ingressport.SessionHook = (*App)(nil)

// PrepareAgentNotification ingress hook：upsert 会话、waiting 态追加提示行、快照升级配置。
// 返回最终通知内容与会话 public id。
func (a *App) PrepareAgentNotification(ctx context.Context, ownerID string, rule *ingressdomain.Rule,
	ev ingressdomain.Event, content string, now time.Time) (string, string, error) {
	sessionID := ev.Vars["sessionId"]
	if sessionID == "" {
		return content, "", nil
	}
	escTargets, escAfter, escMax := escalateSnapshot(rule)
	apply := func(s *domain.Session) {
		s.ApplyEvent(ev.Vars["agent"], ev.Vars["event"], ev.Vars["priority"],
			ev.Vars["title"], ev.Vars["message"], ev.Vars["project"], ev.Vars["branch"], ev.Vars["model"],
			"", escTargets, escAfter, escMax, now)
	}
	finalize := func(s *domain.Session) string {
		final := s.AppendHint(content)
		if s.ReminderWorthy {
			s.LastNotification = final
		}
		return final
	}
	sess, err := a.repo.FindBySessionID(ctx, ownerID, sessionID)
	if err != nil {
		return content, "", err
	}
	if sess == nil {
		sess = &domain.Session{
			PublicID: a.ids.New(), OwnerID: ownerID, SessionID: sessionID,
			FirstSeenAt: now, LastEventAt: now,
		}
		apply(sess)
		final := finalize(sess)
		generated := sess.PublicID
		if err := a.repo.Create(ctx, sess); err != nil {
			return content, "", err
		}
		// 并发建会话：Create 唯一键冲突时仓储回填已有行（不含本次事件），
		// 重新应用事件并写回，避免本次事件静默丢失。
		if sess.PublicID != generated {
			apply(sess)
			final = finalize(sess)
			if err := a.repo.Update(ctx, sess); err != nil {
				return final, sess.PublicID, err
			}
		}
		return final, sess.PublicID, nil
	}
	apply(sess)
	final := finalize(sess)
	// 一次写入落全量状态（含 LastNotification），消除建/改两段写间的事件丢失窗口。
	if err := a.repo.Update(ctx, sess); err != nil {
		return final, sess.PublicID, err
	}
	return final, sess.PublicID, nil
}

func escalateSnapshot(rule *ingressdomain.Rule) ([]string, int, int) {
	if rule == nil || rule.Escalate == nil {
		return nil, 0, 0
	}
	maxRepeats := rule.Escalate.MaxRepeats
	if maxRepeats <= 0 {
		maxRepeats = 3
	}
	return rule.Escalate.Channels, rule.Escalate.AfterMinutes, maxRepeats
}

// Confirm HTTP 确认入口（owner scope，admin 全量）。
func (a *App) Confirm(ctx context.Context, ownerID, publicID string, action domain.ConfirmAction,
	reason, operator string) (string, error) {
	sess, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return "", err
	}
	reply, err := sess.Confirm(action, reason, operator, a.clock.Now())
	if err != nil {
		return "", err
	}
	if err := a.repo.Update(ctx, sess); err != nil {
		return "", err
	}
	return reply, nil
}

type SessionDTO struct {
	ID             string     `json:"id"`
	SessionID      string     `json:"session_id"`
	Agent          string     `json:"agent,omitempty"`
	State          string     `json:"state"`
	Priority       string     `json:"priority"`
	LastEvent      string     `json:"last_event,omitempty"`
	LastMessage    string     `json:"last_message,omitempty"`
	Project        string     `json:"project,omitempty"`
	Branch         string     `json:"branch,omitempty"`
	Model          string     `json:"model,omitempty"`
	AckedBy        string     `json:"acked_by,omitempty"`
	AckedAt        *time.Time `json:"acked_at,omitempty"`
	AckReason      string     `json:"ack_reason,omitempty"`
	LastAckAction  string     `json:"last_ack_action,omitempty"`
	EscalatedCount int        `json:"escalated_count"`
	FirstSeenAt    time.Time  `json:"first_seen_at"`
	LastEventAt    time.Time  `json:"last_event_at"`
}

func (a *App) List(ctx context.Context, ownerID string, all bool, state, priority, agent string, page pagination.Page) (pagination.Result[SessionDTO], error) {
	rows, total, err := a.repo.List(ctx, port.SessionFilter{
		OwnerID: ownerID, All: all, State: state, Priority: priority, Agent: agent,
		Page: page.Page, PageSize: page.Size,
	})
	if err != nil {
		return pagination.Result[SessionDTO]{}, err
	}
	items := make([]SessionDTO, 0, len(rows))
	for _, s := range rows {
		items = append(items, toSessionDTO(s))
	}
	return pagination.Result[SessionDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) Get(ctx context.Context, ownerID, publicID string) (*SessionDTO, error) {
	s, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	dto := toSessionDTO(s)
	return &dto, nil
}

// Ack agent 侧回传轮询（token-gated）：按 owner+session_id 取最近确认。
// 会话不存在返回 404 语义；未确认时 ack 为 nil。
func (a *App) Ack(ctx context.Context, ownerID, sessionID string) (*AckResult, error) {
	sess, err := a.repo.FindBySessionID(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, domain.ErrNotFound
	}
	out := &AckResult{SessionID: sessionID}
	if sess.AckedAt != nil {
		out.Ack = &AckPayload{
			Action: sess.LastAckAction, By: sess.AckedBy,
			Reason: sess.AckReason, At: sess.AckedAt,
		}
	}
	return out, nil
}

type AckResult struct {
	SessionID string      `json:"session_id"`
	Ack       *AckPayload `json:"ack"`
}

type AckPayload struct {
	Action string     `json:"action"`
	By     string     `json:"by,omitempty"`
	Reason string     `json:"reason,omitempty"`
	At     *time.Time `json:"at,omitempty"`
}

// LookupAck 供 ingress token-gated 端点使用的扁平视图：
// found=false → 会话不存在；acked=false → 尚未确认。
func (a *App) LookupAck(ctx context.Context, ownerID, sessionID string,
) (found bool, acked bool, action, by, reason string, at *time.Time, err error) {
	sess, err := a.repo.FindBySessionID(ctx, ownerID, sessionID)
	if err != nil {
		return false, false, "", "", "", nil, err
	}
	if sess == nil {
		return false, false, "", "", "", nil, nil
	}
	if sess.AckedAt == nil {
		return true, false, "", "", "", nil, nil
	}
	return true, true, sess.LastAckAction, sess.AckedBy, sess.AckReason, sess.AckedAt, nil
}

// EscalateTick 待确认提醒巡检：waiting+未 ack+到期 → 重发最近通知（含提示行），限次。
func (a *App) EscalateTick(ctx context.Context, now time.Time, limit int) (int, error) {
	due, err := a.repo.ReminderDue(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, s := range due {
		notification := s.LastNotification
		if notification == "" {
			notification = s.LastMessage
		}
		if notification == "" {
			continue // 无内容可提醒（历史坏数据），跳过而非发空提醒
		}
		prefix := fmt.Sprintf("⏰ [提醒 x%d] ", s.EscalatedCount+1)
		delivered := 0
		seen := map[string]bool{}
		for _, ch := range s.EscalateTargets {
			if ch == "" || seen[ch] {
				continue
			}
			seen[ch] = true
			if err := a.sender.QuickEnqueue(ctx, s.OwnerID, ch, prefix+notification); err != nil {
				logx.Warn("agent reminder enqueue failed", "session", s.PublicID, "channel", ch, "error", err)
				continue
			}
			delivered++
		}
		if delivered == 0 {
			continue
		}
		if err := a.repo.MarkReminded(ctx, s.ID, now); err != nil {
			logx.Warn("agent reminder mark failed", "session", s.PublicID, "error", err)
			continue
		}
		sent++
	}
	return sent, nil
}

func toSessionDTO(s *domain.Session) SessionDTO {
	return SessionDTO{
		ID: s.PublicID, SessionID: s.SessionID, Agent: s.Agent, State: string(s.State),
		Priority: string(s.Priority), LastEvent: s.LastEvent, LastMessage: s.LastMessage,
		Project: s.Project, Branch: s.Branch, Model: s.Model,
		AckedBy: s.AckedBy, AckedAt: s.AckedAt, AckReason: s.AckReason,
		LastAckAction: s.LastAckAction, EscalatedCount: s.EscalatedCount,
		FirstSeenAt: s.FirstSeenAt, LastEventAt: s.LastEventAt,
	}
}
