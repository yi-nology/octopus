package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// State 会话状态机。
type State string

const (
	StateRunning           State = "running"
	StateWaitingPermission State = "waiting_permission"
	StateWaitingInput      State = "waiting_input"
	StateDone              State = "done"
	StateError             State = "error"
)

// Priority 通知优先级。
type Priority string

const (
	PriorityInfo   Priority = "info"
	PriorityNormal Priority = "normal"
	PriorityUrgent Priority = "urgent"
)

// ConfirmAction 确认动作（HTTP 语义名，与 ack 回传一致）。
type ConfirmAction string

const (
	ConfirmApprove ConfirmAction = "approve"
	ConfirmDeny    ConfirmAction = "deny"
	ConfirmDone    ConfirmAction = "done"
)

// EventState 事件 → 状态（reminderWorthy=是否需要人工确认）。
func EventState(event string) (State, bool) {
	switch event {
	case "permission_request":
		return StateWaitingPermission, true
	case "input_required":
		return StateWaitingInput, true
	case "error":
		return StateError, false
	case "session_end":
		return StateDone, false
	default:
		return StateRunning, false
	}
}

// DefaultPriority 事件默认优先级；explicit 非 info/normal/urgent 时忽略。
func DefaultPriority(event, explicit string) Priority {
	switch Priority(explicit) {
	case PriorityInfo, PriorityNormal, PriorityUrgent:
		return Priority(explicit)
	}
	switch event {
	case "permission_request", "input_required":
		return PriorityUrgent
	case "error":
		return PriorityNormal
	default:
		return PriorityInfo
	}
}

func WaitingState(s State) bool {
	return s == StateWaitingPermission || s == StateWaitingInput
}

// Session agent 会话：session_id 非空的事件聚合为有状态会话（P2）。
type Session struct {
	ID             uint64
	PublicID       string
	OwnerID        string
	IngestID       uint64
	SessionID      string
	Agent          string
	State          State
	ReminderWorthy bool
	Priority       Priority
	LastEvent      string
	LastMessage    string
	// LastNotification 最近一次实际发出的通知内容（含提示行；提醒重发复用）
	LastNotification string
	Project          string
	Branch           string
	Model            string

	AckedBy       string
	AckedAt       *time.Time
	AckReason     string
	LastAckAction string

	EscalateTargets  []string
	EscalateAfterMin int
	EscalateMax      int
	EscalatedCount   int
	LastEscalatedAt  *time.Time

	FirstSeenAt time.Time
	LastEventAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ApplyEvent 把事件快照刷进会话（新建/更新共用）：
// 新事件重置 ack 与提醒计数（done/error 会话收到新事件视为会话延续）。
func (s *Session) ApplyEvent(agent, event, explicitPriority, title, message, project, branch, model, notification string,
	escTargets []string, escAfterMin, escMax int, now time.Time) {
	state, worthy := EventState(event)
	s.Agent = agent
	s.State = state
	s.ReminderWorthy = worthy
	s.Priority = DefaultPriority(event, explicitPriority)
	s.LastEvent = event
	s.LastEventAt = now
	if notification != "" {
		s.LastNotification = notification
	}
	// 用本次事件的 title/message 重建摘要（不拼接旧事件），避免无 title 的新事件
	// 把上一次会话内容追加进来造成上下文串味。
	switch {
	case message != "" && title != "":
		s.LastMessage = message + "\n" + title
	case message != "":
		s.LastMessage = message
	case title != "":
		s.LastMessage = title
	}
	_ = project
	_ = branch
	_ = model
	s.Project, s.Branch, s.Model = project, branch, model
	s.EscalateTargets = escTargets
	s.EscalateAfterMin = escAfterMin
	if escMax > 0 {
		s.EscalateMax = escMax
	} else {
		s.EscalateMax = 3
	}
	// 新事件重置确认与提醒
	s.AckedBy = ""
	s.AckedAt = nil
	s.AckReason = ""
	s.LastAckAction = ""
	s.EscalatedCount = 0
	s.LastEscalatedAt = nil
	if s.FirstSeenAt.IsZero() {
		s.FirstSeenAt = now
	}
}

// AppendHint 待确认通知追加确认提示行（HTTP 确认入口；IM 指令随 receive ABI 批次）。
func (s *Session) AppendHint(content string) string {
	if !s.ReminderWorthy {
		return content
	}
	return content + "\n\n⚠️ 待人工确认 · 会话 " + s.PublicID +
		"：POST /api/v1/agent/sessions/" + s.PublicID + "/confirm {\"action\":\"approve|deny|done\"}（网页端同步开放）"
}

// Confirm 确认状态机：approve→running；deny→done（可带原因）；done→done。
// ack 即停提醒（计数归零）。返回回执文案。
func (s *Session) Confirm(action ConfirmAction, reason, operator string, now time.Time) (string, error) {
	switch action {
	case ConfirmApprove, ConfirmDeny, ConfirmDone:
	default:
		return "", ErrInvalidAction
	}
	operator = strings.TrimSpace(operator)
	if operator == "" {
		operator = "unknown"
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 1024 {
		reason = string([]rune(reason)[:1024])
	}
	s.AckedBy = operator
	s.AckedAt = &now
	s.EscalatedCount = 0
	s.LastEscalatedAt = nil
	s.LastAckAction = string(action)
	s.AckReason = "" // 覆盖式确认：上一次拒绝原因不得残留到 approve/done
	switch action {
	case ConfirmApprove:
		s.State = StateRunning
		s.ReminderWorthy = false
	case ConfirmDeny:
		s.State = StateDone
		s.ReminderWorthy = false
		if reason != "" {
			s.AckReason = reason
		}
	default: // done
		s.State = StateDone
		s.ReminderWorthy = false
	}
	return confirmReply(action, s.PublicID, operator, s.AckReason), nil
}

func confirmReply(action ConfirmAction, publicID, operator, reason string) string {
	label := map[ConfirmAction]string{ConfirmApprove: "✅ 已确认", ConfirmDeny: "❌ 已拒绝", ConfirmDone: "✔️ 已结束"}[action]
	out := label + " 会话 " + publicID + "（by " + operator + "）"
	if reason != "" {
		out += "，原因：" + reason
	}
	return out
}

// NextReminderAt 下次提醒到期时间。
func (s *Session) NextReminderAt() time.Time {
	base := s.LastEventAt
	if s.LastEscalatedAt != nil && s.LastEscalatedAt.After(base) {
		base = *s.LastEscalatedAt
	}
	return base.Add(time.Duration(s.EscalateAfterMin) * time.Minute)
}

// DueForReminder 是否到期待提醒（worker 用）。
func (s *Session) DueForReminder(now time.Time) bool {
	if !s.ReminderWorthy || s.AckedAt != nil || s.EscalateAfterMin <= 0 ||
		len(s.EscalateTargets) == 0 || s.EscalatedCount >= s.EscalateMax {
		return false
	}
	return !now.Before(s.NextReminderAt())
}
