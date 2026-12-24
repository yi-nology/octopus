package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/modules/ingress/port"
)

// ------- fakes -------

type fakeIngests struct{ ing *domain.Ingest }

func (f *fakeIngests) Create(context.Context, *domain.Ingest) error            { return nil }
func (f *fakeIngests) Update(context.Context, *domain.Ingest) error            { return nil }
func (f *fakeIngests) GetByID(context.Context, uint64) (*domain.Ingest, error) { return f.ing, nil }
func (f *fakeIngests) GetByPublicID(context.Context, string, string) (*domain.Ingest, error) {
	return f.ing, nil
}
func (f *fakeIngests) GetByToken(_ context.Context, token string) (*domain.Ingest, error) {
	if f.ing == nil || f.ing.Token != token {
		return nil, domain.ErrNotFound
	}
	return f.ing, nil
}
func (f *fakeIngests) List(context.Context, port.IngestFilter) ([]*domain.Ingest, int64, error) {
	return nil, 0, nil
}
func (f *fakeIngests) Archive(context.Context, string, string) error { return nil }

type fakeTickets struct {
	byFp      map[string]*domain.Ticket
	created   []*domain.Ticket
	resolved  int
	escalated []*domain.Ticket
}

func newFakeTickets() *fakeTickets {
	return &fakeTickets{byFp: map[string]*domain.Ticket{}}
}

func (f *fakeTickets) Create(_ context.Context, t *domain.Ticket) error {
	if _, ok := f.byFp[t.Fingerprint]; ok {
		return errors.New("dup")
	}
	t.ID = uint64(len(f.created) + 1)
	f.byFp[t.Fingerprint] = t
	f.created = append(f.created, t)
	return nil
}
func (f *fakeTickets) Update(_ context.Context, t *domain.Ticket) error {
	f.byFp[t.Fingerprint] = t
	return nil
}
func (f *fakeTickets) GetByID(_ context.Context, id uint64) (*domain.Ticket, error) {
	for _, t := range f.byFp {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, domain.ErrTicketNotFound
}
func (f *fakeTickets) GetByPublicID(_ context.Context, _, publicID string) (*domain.Ticket, error) {
	for _, t := range f.byFp {
		if t.PublicID == publicID {
			return t, nil
		}
	}
	return nil, domain.ErrTicketNotFound
}
func (f *fakeTickets) FindByFingerprint(_ context.Context, _ uint64, fp string) (*domain.Ticket, error) {
	return f.byFp[fp], nil
}
func (f *fakeTickets) List(context.Context, port.TicketFilter) ([]*domain.Ticket, int64, error) {
	return nil, 0, nil
}
func (f *fakeTickets) IncrementSuppressed(_ context.Context, id uint64) error {
	for _, t := range f.byFp {
		if t.ID == id {
			t.SuppressedCount++
		}
	}
	return nil
}
func (f *fakeTickets) Resolve(_ context.Context, id uint64, now time.Time) error {
	for _, t := range f.byFp {
		if t.ID == id && t.Status == domain.StatusFiring {
			t.Status = domain.StatusResolved
			t.ResolvedAt = &now
			f.resolved++
		}
	}
	return nil
}
func (f *fakeTickets) EscalateDue(context.Context, time.Time, time.Time, int) ([]*domain.Ticket, error) {
	var due []*domain.Ticket
	for _, t := range f.byFp {
		if t.DueForEscalate(time.Now().UTC()) {
			due = append(due, t)
		}
	}
	return due, nil
}
func (f *fakeTickets) MarkEscalated(_ context.Context, id uint64, now time.Time) error {
	for _, t := range f.byFp {
		if t.ID == id {
			t.EscalatedCount++
			at := now
			t.LastEscalatedAt = &at
			f.escalated = append(f.escalated, t)
		}
	}
	return nil
}

type fakeSource struct{ ev domain.Event }

func (f fakeSource) Parse([]byte) (domain.Event, error) { return f.ev, nil }

type fakeSources struct{ p fakeSource }

func (f fakeSources) Get(string) (port.SourceParser, bool) { return f.p, true }

type fakeRenderer struct{ rendered []string }

func (f *fakeRenderer) RenderByID(_ context.Context, _, _ string, _ map[string]any) (string, error) {
	f.rendered = append(f.rendered, "byID")
	return "rendered-by-template", nil
}
func (f *fakeRenderer) RenderText(_ context.Context, content string, _ map[string]any) (string, error) {
	f.rendered = append(f.rendered, "text:"+content[:min(12, len(content))])
	return "rendered-default", nil
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type fakeDeliverer struct {
	sent []struct{ ch, content string }
}

func (f *fakeDeliverer) QuickEnqueue(_ context.Context, _, ch, content string) error {
	f.sent = append(f.sent, struct{ ch, content string }{ch, content})
	return nil
}

type fakeChecker struct{}

func (fakeChecker) ValidateChannel(context.Context, string, string) error  { return nil }
func (fakeChecker) ValidateTemplate(context.Context, string, string) error { return nil }

// ------- helpers -------

func promEvent(status domain.Status) domain.Event {
	return domain.Event{
		Source: "prometheus", Status: status, Severity: "critical", Title: "HighCPU",
		Fingerprint: "fp-default",
		Vars: map[string]string{
			"alertname": "HighCPU", "instance": "i1", "env": "prod",
			"severity": "critical", "status": string(status),
		},
		DefaultTemplate: "{{.status}} {{.alertname}}",
	}
}

type appKit struct {
	app      *App
	ingests  *fakeIngests
	tickets  *fakeTickets
	renderer *fakeRenderer
	deliver  *fakeDeliverer
}

func newKit(ing *domain.Ingest, ev domain.Event) *appKit {
	ingests := &fakeIngests{ing: ing}
	tickets := newFakeTickets()
	renderer := &fakeRenderer{}
	deliver := &fakeDeliverer{}
	a := New(ingests, tickets, fakeSources{fakeSource{ev: ev}}, renderer, deliver, fakeChecker{},
		id.NewULID(), clock.System{})
	return &appKit{app: a, ingests: ingests, tickets: tickets, renderer: renderer, deliver: deliver}
}

func ingestWith(cfg domain.Config) *domain.Ingest {
	ing, _ := domain.NewIngest("01JING", "u1", "am", "prometheus", "tok", cfg, time.Now().UTC())
	return ing
}

// ------- pipeline tests -------

func TestDefaultPipelineDelivers(t *testing.T) {
	ing := ingestWith(domain.Config{Targets: []string{"01JC1", "01JC2"}})
	kit := newKit(ing, promEvent(domain.StatusFiring))
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", []byte(`{}`))
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.Equal(t, 2, res.Delivered)
	require.Len(t, kit.deliver.sent, 2)
	require.Equal(t, "rendered-default", kit.deliver.sent[0].content)
}

func TestDefaultPipelineDedupesDuplicateTargets(t *testing.T) {
	ing := ingestWith(domain.Config{Targets: []string{"01JC1", "01JC1", "01JC2", ""}})
	kit := newKit(ing, promEvent(domain.StatusFiring))
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.Equal(t, 2, res.Delivered)
	require.Len(t, kit.deliver.sent, 2)
}

func TestRuleDedupGroupBySeesEnrichedVars(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match: domain.RuleMatch{Severity: []string{"critical"}},
		Enrich: map[string]map[string]string{
			"env": {"prod": "production"},
		},
		Dedup:   &domain.RuleDedup{GroupBy: []string{"env"}, WindowSeconds: 300},
		Actions: []domain.RuleAction{{Channels: []string{"01JC1"}}},
	}}}
	ev := promEvent(domain.StatusFiring)
	ev.Vars["env"] = "prod"
	kit := newKit(ingestWith(cfg), ev)
	res1, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res1.Accepted)

	// Parser 的默认指纹相同；按 enrich 后的 env 分组仍应命中同一工单
	ev2 := promEvent(domain.StatusFiring)
	ev2.Vars["env"] = "prod"
	kit.app.sources = fakeSources{fakeSource{ev: ev2}}
	res2, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res2.Suppressed)
	require.Equal(t, res1.TicketPublicID, res2.TicketPublicID)
}

func TestDefaultPipelineSeverityAndIgnoreResolved(t *testing.T) {
	ing := ingestWith(domain.Config{
		Targets: []string{"01JC1"}, SeverityFilter: []string{"warning"}, IgnoreResolved: true,
	})
	kit := newKit(ing, promEvent(domain.StatusFiring))
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.False(t, res.Accepted)
	require.Contains(t, res.Reason, "filtered")

	kit2 := newKit(ing, promEvent(domain.StatusResolved))
	res2, err := kit2.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.False(t, res2.Accepted)
	require.Contains(t, res2.Reason, "ignored")
}

func TestRulePipelineSilenceAndDedup(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Name: "crit", Match: domain.RuleMatch{Severity: []string{"critical"}},
		Silence:  []domain.RuleSilence{{Match: map[string]string{"alertname": "HighCPU"}}},
		Dedup:    &domain.RuleDedup{GroupBy: []string{"alertname", "instance"}, WindowSeconds: 300},
		Actions:  []domain.RuleAction{{Channels: []string{"01JC1"}}},
		Escalate: &domain.RuleEscalate{AfterMinutes: 30, Channels: []string{"01JESC"}, MaxRepeats: 2},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.False(t, res.Accepted)
	require.Contains(t, res.Reason, "silenced")
	require.Empty(t, kit.deliver.sent)
	require.Empty(t, kit.tickets.created)
}

func TestRulePipelineDedupSuppressThenPass(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:   domain.RuleMatch{Severity: []string{"critical"}},
		Dedup:   &domain.RuleDedup{GroupBy: []string{"alertname", "instance"}, WindowSeconds: 300},
		Actions: []domain.RuleAction{{Channels: []string{"01JC1"}}},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	res1, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res1.Accepted)
	require.Len(t, kit.tickets.created, 1)
	require.NotEmpty(t, res1.TicketPublicID)

	// 窗口内第二次 → 抑制
	res2, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res2.Suppressed)
	require.False(t, res2.Accepted)
	require.Equal(t, 1, kit.tickets.byFp[dedupFp()].SuppressedCount)
	// 仍只有首次放行那一条投递
	require.Len(t, kit.deliver.sent, 1)

	// 窗口外（推进 last_notified）→ 放行且 suppressedCount 透出
	tk := kit.tickets.byFp[dedupFp()]
	old := time.Now().UTC().Add(-10 * time.Minute)
	tk.LastNotifiedAt = old
	res3, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res3.Accepted)
	require.Len(t, kit.deliver.sent, 2)
}

func TestRulePipelineResolvedClosesTicket(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:   domain.RuleMatch{Severity: []string{"critical"}},
		Dedup:   &domain.RuleDedup{GroupBy: []string{"alertname", "instance"}, WindowSeconds: 300},
		Actions: []domain.RuleAction{{Channels: []string{"01JC1"}}},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	_, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.Len(t, kit.tickets.created, 1)

	kit.app = New(kit.ingests, kit.tickets, fakeSources{fakeSource{ev: promEvent(domain.StatusResolved)}},
		kit.renderer, kit.deliver, fakeChecker{}, id.NewULID(), clock.System{})
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.Equal(t, 1, kit.tickets.resolved)
	tk := kit.tickets.byFp[dedupFp()]
	require.Equal(t, domain.StatusResolved, tk.Status)
}

func TestRulePipelineUpsertsTicketWithEscalate(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:    domain.RuleMatch{Severity: []string{"critical"}},
		Actions:  []domain.RuleAction{{Channels: []string{"01JC1"}}},
		Escalate: &domain.RuleEscalate{AfterMinutes: 30, Channels: []string{"01JESC"}, MaxRepeats: 2},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.Len(t, kit.tickets.created, 1)
	tk := kit.tickets.created[0]
	require.Equal(t, []string{"01JESC"}, tk.EscalateTargets)
	require.Equal(t, 30, tk.EscalateAfterMin)
	require.Equal(t, 2, tk.EscalateMax)
	require.Equal(t, "fp-default", tk.Fingerprint)

	// 续单：不新建
	res2, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res2.Accepted)
	require.Len(t, kit.tickets.created, 1)
}

func TestEscalateTickResendsWithPrefix(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:    domain.RuleMatch{},
		Actions:  []domain.RuleAction{{Channels: []string{"01JC1"}}},
		Escalate: &domain.RuleEscalate{AfterMinutes: 1, Channels: []string{"01JESC"}, MaxRepeats: 1},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	_, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	tk := kit.tickets.created[0]
	// 人为构造到期
	old := time.Now().UTC().Add(-2 * time.Minute)
	tk.LastNotifiedAt = old

	n, err := kit.app.EscalateTick(context.Background(), time.Now().UTC(), 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Len(t, kit.deliver.sent, 2)
	esc := kit.deliver.sent[1]
	require.Equal(t, "01JESC", esc.ch)
	require.Contains(t, esc.content, "⏰ [升级提醒 x1]")
	require.Contains(t, esc.content, "rendered-default")
	require.Equal(t, 1, tk.EscalatedCount)
	// max=1 已用完 → 不再升级
	n2, _ := kit.app.EscalateTick(context.Background(), time.Now().UTC(), 10)
	require.Equal(t, 0, n2)
}

func TestTemplateOverridePrecedence(t *testing.T) {
	cfg := domain.Config{
		DefaultTemplateID: "01JTPL-DEFAULT",
		Rules: []domain.Rule{{
			Match:   domain.RuleMatch{},
			Actions: []domain.RuleAction{{Channels: []string{"01JC1"}, TemplateID: "01JTPL-ACTION"}},
		}},
	}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	_, err := kit.app.HandleIngest(context.Background(), "tok", "01JTPL-QUERY", []byte(`{}`))
	require.NoError(t, err)
	require.Equal(t, []string{"byID"}, kit.renderer.rendered)

	kit2 := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	_, err = kit2.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.Equal(t, []string{"byID"}, kit2.renderer.rendered)
}

func dedupFp() string {
	return domain.DedupFingerprint([]string{"alertname", "instance"}, map[string]string{
		"alertname": "HighCPU", "instance": "i1",
	}, "")
}

type fakeSubscribers struct{}

func (fakeSubscribers) Resolve(_ context.Context, uids []string, _ string, _ string, _ time.Time) []string {
	var out []string
	for _, uid := range uids {
		out = append(out, "sub-"+uid)
	}
	return out
}

func TestRuleActionSubscribersMerged(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:   domain.RuleMatch{},
		Actions: []domain.RuleAction{{Channels: []string{"01JC1"}, Subscribers: []string{"alice", "bob"}}},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	kit.app = kit.app.WithSubscriberResolver(fakeSubscribers{})
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res.Accepted)
	// 直连 01JC1 + 订阅人解析 sub-alice/sub-bob，去重后 3 通道
	require.Equal(t, 3, res.Delivered)
	chs := map[string]bool{}
	for _, s := range kit.deliver.sent {
		chs[s.ch] = true
	}
	require.True(t, chs["01JC1"])
	require.True(t, chs["sub-alice"])
	require.True(t, chs["sub-bob"])
}

// 仅 subscribers、无直连 channels 的动作同样有效（此前被 len(Channels)==0 跳过）。
func TestRuleActionSubscribersOnlyDelivers(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:   domain.RuleMatch{},
		Actions: []domain.RuleAction{{Subscribers: []string{"alice"}}},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	kit.app = kit.app.WithSubscriberResolver(fakeSubscribers{})
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.True(t, res.Accepted)
	require.Equal(t, 1, res.Delivered)
	require.Len(t, kit.deliver.sent, 1)
	require.Equal(t, "sub-alice", kit.deliver.sent[0].ch)
}

func TestSubscribersSkippedWithoutResolver(t *testing.T) {
	cfg := domain.Config{Rules: []domain.Rule{{
		Match:   domain.RuleMatch{},
		Actions: []domain.RuleAction{{Subscribers: []string{"alice"}}},
	}}}
	kit := newKit(ingestWith(cfg), promEvent(domain.StatusFiring))
	res, err := kit.app.HandleIngest(context.Background(), "tok", "", nil)
	require.NoError(t, err)
	require.False(t, res.Accepted)
	require.Contains(t, res.Reason, "no routing action delivered")
}

func TestNewIngestTokenStrength(t *testing.T) {
	// 免鉴权 URL 凭证：crypto/rand 48 hex（192-bit），非 ULID（时间可预测 + 仅 80-bit 随机）
	t1, err := newIngestToken()
	require.NoError(t, err)
	t2, err := newIngestToken()
	require.NoError(t, err)
	require.Len(t, t1, 48)
	require.Len(t, t2, 48)
	require.NotEqual(t, t1, t2)
	require.Regexp(t, `^[0-9a-f]{48}$`, t1)
	// 不应再是 ULID 形态（ULID 26 字符大写 base32）
	require.NotEqual(t, 26, len(t1))
}
