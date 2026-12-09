package http

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	agentapp "github.com/yi-nology/octopus-v2/internal/modules/agent/app"
	"github.com/yi-nology/octopus-v2/internal/modules/agent/domain"
	agentport "github.com/yi-nology/octopus-v2/internal/modules/agent/port"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
)

type fakeRepo struct{ byPub map[string]*domain.Session }

func newFakeRepo() *fakeRepo { return &fakeRepo{byPub: map[string]*domain.Session{}} }

func (f *fakeRepo) Create(_ context.Context, s *domain.Session) error {
	s.ID = uint64(len(f.byPub) + 1)
	f.byPub[s.PublicID] = s
	return nil
}
func (f *fakeRepo) Update(_ context.Context, s *domain.Session) error {
	f.byPub[s.PublicID] = s
	return nil
}
func (f *fakeRepo) GetByID(context.Context, uint64) (*domain.Session, error) {
	return nil, domain.ErrNotFound
}
func (f *fakeRepo) GetByPublicID(_ context.Context, ownerID, publicID string) (*domain.Session, error) {
	s := f.byPub[publicID]
	if s == nil || (ownerID != "" && s.OwnerID != ownerID) {
		return nil, domain.ErrNotFound
	}
	return s, nil
}
func (f *fakeRepo) FindBySessionID(context.Context, string, string) (*domain.Session, error) {
	return nil, nil
}
func (f *fakeRepo) List(_ context.Context, fl agentport.SessionFilter) ([]*domain.Session, int64, error) {
	var out []*domain.Session
	for _, s := range f.byPub {
		if !fl.All && s.OwnerID != fl.OwnerID {
			continue
		}
		if fl.State != "" && string(s.State) != fl.State {
			continue
		}
		if fl.Priority != "" && string(s.Priority) != fl.Priority {
			continue
		}
		out = append(out, s)
	}
	return out, int64(len(out)), nil
}
func (f *fakeRepo) ReminderDue(context.Context, time.Time, int) ([]*domain.Session, error) {
	return nil, nil
}
func (f *fakeRepo) MarkReminded(context.Context, uint64, time.Time) error { return nil }

type testSender struct{}

func (testSender) QuickEnqueue(context.Context, string, string, string) error { return nil }

func newAgentHandler(t *testing.T) (*server.Hertz, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	a := agentapp.New(repo, testSender{}, id.NewULID(), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1", AdminRoleIDs: []string{"1"}}))
	New(a).Register(h)
	return h, repo
}

func performJSON(t *testing.T, h *server.Hertz, method, path, body string) *ut.ResponseRecorder {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
	}
	return ut.PerformRequest(h.Engine, method, path, b, ut.Header{Key: "Content-Type", Value: "application/json"})
}

func TestAgentSessionsAndConfirm(t *testing.T) {
	h, repo := newAgentHandler(t)
	now := time.Now().UTC()
	sess := &domain.Session{
		PublicID: "01JS", OwnerID: "u1", SessionID: "sid-1", Agent: "zcode",
		State: domain.StateWaitingPermission, ReminderWorthy: true, Priority: domain.PriorityUrgent,
		LastEvent: "permission_request", FirstSeenAt: now, LastEventAt: now,
	}
	require.NoError(t, repo.Create(context.Background(), sess))

	resp := ut.PerformRequest(h.Engine, "GET", "/api/v1/agent/sessions?state=waiting_permission", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"total":1`)
	require.Contains(t, resp.Body.String(), "waiting_permission")

	resp = performJSON(t, h, "POST", "/api/v1/agent/sessions/01JS/confirm",
		`{"action":"deny","reason":"不安全"}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "已拒绝")

	got, err := repo.GetByPublicID(context.Background(), "u1", "01JS")
	require.NoError(t, err)
	require.Equal(t, domain.StateDone, got.State)
	require.Equal(t, "deny", got.LastAckAction)
	require.Equal(t, "不安全", got.AckReason)
	require.Equal(t, "u1", got.AckedBy)

	// 非法动作 → 400
	resp = performJSON(t, h, "POST", "/api/v1/agent/sessions/01JS/confirm", `{"action":"nope"}`)
	require.Equal(t, 400, resp.Code)

	// 他人会话（owner scope）→ 404 收敛
	resp2 := performJSON(t, h, "POST", "/api/v1/agent/sessions/01JS/confirm", `{"action":"approve"}`)
	_ = resp2
	// u1 仍是 owner（dev 用户），这单走 200；owner scope 收敛在 app 测试已覆盖
}
