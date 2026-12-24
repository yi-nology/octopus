package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEventState(t *testing.T) {
	cases := map[string]struct {
		state  State
		worthy bool
	}{
		"permission_request": {StateWaitingPermission, true},
		"input_required":     {StateWaitingInput, true},
		"error":              {StateError, false},
		"session_end":        {StateDone, false},
		"task_complete":      {StateRunning, false},
	}
	for ev, want := range cases {
		st, worthy := EventState(ev)
		require.Equal(t, want.state, st, ev)
		require.Equal(t, want.worthy, worthy, ev)
	}
}

func TestDefaultPriority(t *testing.T) {
	require.Equal(t, PriorityUrgent, DefaultPriority("permission_request", ""))
	require.Equal(t, PriorityUrgent, DefaultPriority("input_required", ""))
	require.Equal(t, PriorityNormal, DefaultPriority("error", ""))
	require.Equal(t, PriorityInfo, DefaultPriority("task_complete", ""))
	require.Equal(t, PriorityUrgent, DefaultPriority("task_complete", "urgent"))
	require.Equal(t, PriorityInfo, DefaultPriority("task_complete", "nope"))
}

func newSession() *Session {
	return &Session{PublicID: "01JS", OwnerID: "u1", SessionID: "sid-1"}
}

func TestApplyEventResetsAckAndEscalate(t *testing.T) {
	now := time.Now().UTC()
	s := newSession()
	s.State = StateDone
	s.AckedBy = "alice"
	ackedAt := now
	s.AckedAt = &ackedAt
	s.LastAckAction = "approve"
	s.EscalatedCount = 2
	last := now
	s.LastEscalatedAt = &last

	s.ApplyEvent("zcode", "permission_request", "", "需要权限", "rm -rf /tmp",
		"octopus", "main", "glm", "notification", []string{"01JESC"}, 30, 0, now)
	require.Equal(t, StateWaitingPermission, s.State)
	require.True(t, s.ReminderWorthy)
	require.Equal(t, PriorityUrgent, s.Priority)
	require.Equal(t, "notification", s.LastNotification)
	require.Empty(t, s.AckedBy)
	require.Nil(t, s.AckedAt)
	require.Empty(t, s.LastAckAction)
	require.Equal(t, 0, s.EscalatedCount)
	require.Nil(t, s.LastEscalatedAt)
}

// 新事件摘要只反映本次事件；旧事件内容不得被拼接进来。
func TestApplyEventMessageDoesNotLeakPrevious(t *testing.T) {
	now := time.Now().UTC()
	s := newSession()
	s.ApplyEvent("zcode", "permission_request", "", "title1", "msg1", "", "", "", "n", nil, 0, 0, now)
	require.Equal(t, "msg1\ntitle1", s.LastMessage)

	s.ApplyEvent("zcode", "error", "", "", "msg2", "", "", "", "n", nil, 0, 0, now.Add(time.Second))
	require.Equal(t, "msg2", s.LastMessage, "no title must not append previous event message")

	s.ApplyEvent("zcode", "error", "", "title3", "", "", "", "", "n", nil, 0, 0, now.Add(2*time.Second))
	require.Equal(t, "title3", s.LastMessage)
}

func TestAppendHintOnlyWhenWaiting(t *testing.T) {
	now := time.Now().UTC()
	s := newSession()
	s.ApplyEvent("zcode", "task_complete", "", "done", "", "", "", "", "body", nil, 0, 0, now)
	require.False(t, s.ReminderWorthy)
	require.Equal(t, "body", s.AppendHint("body"))

	s2 := newSession()
	s2.ApplyEvent("zcode", "input_required", "", "", "", "", "", "", "body", nil, 0, 0, now)
	require.Equal(t, StateWaitingInput, s2.State)
	hinted := s2.AppendHint("body")
	require.Contains(t, hinted, "01JS")
	require.Contains(t, hinted, "approve")
}

func TestConfirmActions(t *testing.T) {
	now := time.Now().UTC()
	s := newSession()
	s.ApplyEvent("zcode", "permission_request", "", "", "", "", "", "", "n", nil, 0, 0, now)

	reply, err := s.Confirm(ConfirmApprove, "", "alice", now)
	require.NoError(t, err)
	require.Equal(t, StateRunning, s.State)
	require.False(t, s.ReminderWorthy)
	require.Equal(t, "approve", s.LastAckAction)
	require.Equal(t, "alice", s.AckedBy)
	require.NotNil(t, s.AckedAt)
	require.Contains(t, reply, "alice")

	s2 := newSession()
	s2.ApplyEvent("zcode", "input_required", "", "", "", "", "", "", "n", nil, 0, 0, now)
	_, err = s2.Confirm(ConfirmDeny, "太危险", "bob", now)
	require.NoError(t, err)
	require.Equal(t, StateDone, s2.State)
	require.Equal(t, "deny", s2.LastAckAction)
	require.Equal(t, "太危险", s2.AckReason)

	s3 := newSession()
	s3.ApplyEvent("zcode", "permission_request", "", "", "", "", "", "", "n", nil, 0, 0, now)
	_, err = s3.Confirm(ConfirmDone, "", "carol", now)
	require.NoError(t, err)
	require.Equal(t, StateDone, s3.State)

	s4 := newSession()
	_, err = s4.Confirm(ConfirmAction("nope"), "", "dave", now)
	require.ErrorIs(t, err, ErrInvalidAction)

	// 覆盖式确认：后续 approve 清掉先前 deny 原因，且超长原因截断、空操作人兜底
	s5 := newSession()
	s5.ApplyEvent("zcode", "input_required", "", "", "", "", "", "", "n", nil, 0, 0, now)
	_, err = s5.Confirm(ConfirmDeny, "no", "bob", now)
	require.NoError(t, err)
	_, err = s5.Confirm(ConfirmApprove, "ignored", "  ", now)
	require.NoError(t, err)
	require.Equal(t, "", s5.AckReason)
	require.Equal(t, "unknown", s5.AckedBy)
	require.Equal(t, StateRunning, s5.State)

	s6 := newSession()
	s6.ApplyEvent("zcode", "input_required", "", "", "", "", "", "", "n", nil, 0, 0, now)
	longReason := strings.Repeat("因", 1100)
	_, err = s6.Confirm(ConfirmDeny, longReason, "bob", now)
	require.NoError(t, err)
	require.Equal(t, 1024, len([]rune(s6.AckReason)))
}

func TestDueForReminder(t *testing.T) {
	now := time.Now().UTC()
	s := newSession()
	s.ApplyEvent("zcode", "permission_request", "", "", "", "", "", "", "n", []string{"01JESC"}, 1, 2, now)

	require.False(t, s.DueForReminder(now)) // 刚通知，未到期

	future := now.Add(2 * time.Minute)
	require.True(t, s.DueForReminder(future))

	// ack 后停止
	_, _ = s.Confirm(ConfirmApprove, "", "a", future)
	require.False(t, s.DueForReminder(future))

	// 限次
	s2 := newSession()
	s2.ApplyEvent("zcode", "permission_request", "", "", "", "", "", "", "n", []string{"01JESC"}, 1, 1, now)
	mark := now.Add(2 * time.Minute)
	s2.EscalatedCount = 1
	at := mark
	s2.LastEscalatedAt = &at
	require.False(t, s2.DueForReminder(mark.Add(time.Hour)))
}
