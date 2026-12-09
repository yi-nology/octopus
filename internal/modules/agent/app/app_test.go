package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/agent/port"
	ingressdomain "github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

type fakeSessions struct {
	bySid    map[string]*domain.Session
	byPub    map[string]*domain.Session
	reminded []*domain.Session
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{bySid: map[string]*domain.Session{}, byPub: map[string]*domain.Session{}}
}

func (f *fakeSessions) Create(_ context.Context, s *domain.Session) error {
	if _, ok := f.bySid[s.OwnerID+"|"+s.SessionID]; ok {
		if existing := f.bySid[s.OwnerID+"|"+s.SessionID]; existing != nil {
			*s = *existing
			return nil
		}
	}
	s.ID = uint64(len(f.byPub) + 1)
	f.bySid[s.OwnerID+"|"+s.SessionID] = s
	f.byPub[s.PublicID] = s
	return nil
}

func (f *fakeSessions) Update(_ context.Context, s *domain.Session) error {
	f.bySid[s.OwnerID+"|"+s.SessionID] = s
	f.byPub[s.PublicID] = s
	return nil
}

func (f *fakeSessions) GetByID(_ context.Context, id uint64) (*domain.Session, error) {
	for _, s := range f.byPub {
		if s.ID == id {
			return s, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (f *fakeSessions) GetByPublicID(_ context.Context, ownerID, publicID string) (*domain.Session, error) {
	s := f.byPub[publicID]
	if s == nil || (ownerID != "" && s.OwnerID != ownerID) {
		return nil, domain.ErrNotFound
	}
	return s, nil
}

func (f *fakeSessions) FindBySessionID(_ context.Context, ownerID, sessionID string) (*domain.Session, error) {
	return f.bySid[ownerID+"|"+sessionID], nil
}

func (f *fakeSessions) List(context.Context, port.SessionFilter) ([]*domain.Session, int64, error) {
	return nil, 0, nil
}

func (f *fakeSessions) ReminderDue(_ context.Context, now time.Time, _ int) ([]*domain.Session, error) {
	var out []*domain.Session
	for _, s := range f.byPub {
		if s.DueForReminder(now) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeSessions) MarkReminded(_ context.Context, id uint64, now time.Time) error {
	for _, s := range f.byPub {
		if s.ID == id {
			s.EscalatedCount++
			at := now
			s.LastEscalatedAt = &at
			f.reminded = append(f.reminded, s)
		}
	}
	return nil
}

type fakeSender struct {
	sent []struct {
		ch      string
		content string
	}
}

func (f *fakeSender) QuickEnqueue(_ context.Context, _, ch, content string) error {
	f.sent = append(f.sent, struct {
		ch      string
		content string
	}{ch, content})
	return nil
}

type kit struct {
	app    *App
	sess   *fakeSessions
	sender *fakeSender
}

func newKit() *kit {
	sess := newFakeSessions()
	sender := &fakeSender{}
	return &kit{app: New(sess, sender, id.NewULID(), clock.System{}), sess: sess, sender: sender}
}

func agentEvent(event string) ingressdomain.Event {
	return ingressdomain.Event{
		Source: "agent", Status: ingressdomain.StatusFiring,
		Vars: map[string]string{
			"sessionId": "sid-9", "agent": "zcode", "event": event,
			"title": "t", "message": "m", "project": "octopus", "branch": "main", "model": "glm",
		},
	}
}

func escRule(after int) *ingressdomain.Rule {
	return &ingressdomain.Rule{Escalate: &ingressdomain.RuleEscalate{
		AfterMinutes: after, Channels: []string{"01JESC"}, MaxRepeats: 2,
	}}
}

func TestPrepareWaitingAppendsHintAndSnapshot(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	final, sid, err := k.app.PrepareAgentNotification(context.Background(), "u1", escRule(30),
		agentEvent("permission_request"), "body", now)
	require.NoError(t, err)
	require.NotEmpty(t, sid)
	require.Contains(t, final, sid)
	require.Contains(t, final, "approve")

	s := k.sess.bySid["u1|sid-9"]
	require.Equal(t, domain.StateWaitingPermission, s.State)
	require.True(t, s.ReminderWorthy)
	require.Equal(t, domain.PriorityUrgent, s.Priority)
	require.Equal(t, []string{"01JESC"}, s.EscalateTargets)
	require.Equal(t, 30, s.EscalateAfterMin)
	require.Equal(t, 2, s.EscalateMax)
	require.Equal(t, final, s.LastNotification)
}

func TestPrepareRunningNoHint(t *testing.T) {
	k := newKit()
	final, sid, err := k.app.PrepareAgentNotification(context.Background(), "u1", escRule(30),
		agentEvent("task_complete"), "body", time.Now().UTC())
	require.NoError(t, err)
	require.NotEmpty(t, sid)
	require.Equal(t, "body", final)
}

func TestConfirmFlowAndAck(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	_, sid, _ := k.app.PrepareAgentNotification(context.Background(), "u1", escRule(1),
		agentEvent("permission_request"), "body", now)

	reply, err := k.app.Confirm(context.Background(), "u1", sid, domain.ConfirmApprove, "", "alice")
	require.NoError(t, err)
	require.Contains(t, reply, "alice")
	s := k.sess.bySid["u1|sid-9"]
	require.Equal(t, domain.StateRunning, s.State)
	require.Equal(t, "approve", s.LastAckAction)

	ack, err := k.app.Ack(context.Background(), "u1", "sid-9")
	require.NoError(t, err)
	require.NotNil(t, ack.Ack)
	require.Equal(t, "approve", ack.Ack.Action)
	require.Equal(t, "alice", ack.Ack.By)

	// 他人会话不可确认
	_, err = k.app.Confirm(context.Background(), "u2", sid, domain.ConfirmApprove, "", "eve")
	require.ErrorIs(t, err, domain.ErrNotFound)

	// ack 轮询对未知会话 404
	_, err = k.app.Ack(context.Background(), "u1", "nope")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestEscalateTickReminder(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	_, _, _ = k.app.PrepareAgentNotification(context.Background(), "u1", escRule(1),
		agentEvent("permission_request"), "body", now)

	n, err := k.app.EscalateTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n) // 未到期

	n, err = k.app.EscalateTick(context.Background(), now.Add(2*time.Minute), 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Len(t, k.sender.sent, 1)
	require.Contains(t, k.sender.sent[0].content, "⏰ [提醒 x1]")
	require.Contains(t, k.sender.sent[0].content, "待人工确认") // 提示行保留

	// ack 后停止
	_, _, _ = k.app.PrepareAgentNotification(context.Background(), "u1", escRule(1),
		agentEvent("permission_request"), "body2", now)
	// 上一次 Prepare 重置了 ack；确认后新 waiting 事件也会重置，这里直接确认最新会话
	s := k.sess.bySid["u1|sid-9"]
	_, err = s.Confirm(domain.ConfirmDeny, "x", "bob", now)
	require.NoError(t, err)
	require.NoError(t, k.sess.Update(context.Background(), s))
	n, err = k.app.EscalateTick(context.Background(), now.Add(10*time.Minute), 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
}
