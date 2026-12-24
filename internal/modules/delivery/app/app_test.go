package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	channelport "github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/internal/modules/delivery/adapter/notifier"
	"github.com/yi-nology/octopus/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus/internal/modules/delivery/port"
)

type fakeJobs struct {
	job       *domain.Job
	retried   bool
	failed    bool
	succeeded bool
	byIdem    map[struct {
		ch  uint64
		key string
	}]*domain.Job
}

func (f *fakeJobs) Create(_ context.Context, j *domain.Job) error {
	if j.IdempotencyKey != "" {
		k := struct {
			ch  uint64
			key string
		}{j.ChannelID, j.IdempotencyKey}
		if _, exists := f.byIdem[k]; exists {
			return kerrors.New(kerrors.CodeIdempotencyConflict, "duplicate idempotency key")
		}
		f.byIdem[k] = j
	}
	f.job = j
	return nil
}
func (f *fakeJobs) GetByID(context.Context, uint64) (*domain.Job, error) { return f.job, nil }
func (f *fakeJobs) GetByPublicID(context.Context, string, string) (*domain.Job, error) {
	return f.job, nil
}
func (f *fakeJobs) GetByIdempotency(_ context.Context, channelID uint64, key string) (*domain.Job, error) {
	if j, ok := f.byIdem[struct {
		ch  uint64
		key string
	}{channelID, key}]; ok {
		return j, nil
	}
	return nil, nil // miss = no replay
}
func (f *fakeJobs) ListByOwner(context.Context, string, string, int, int) ([]*domain.Job, int64, error) {
	return []*domain.Job{f.job}, 1, nil
}
func (f *fakeJobs) ClaimNext(context.Context, int, time.Time) ([]*domain.Job, error) {
	return nil, nil
}
func (f *fakeJobs) MarkSucceeded(_ context.Context, _ uint64, now time.Time) error {
	f.succeeded = true
	f.job.Status = domain.JobSucceeded
	f.job.FinishedAt = &now
	return nil
}
func (f *fakeJobs) MarkFailed(_ context.Context, _ uint64, now time.Time, code, msg string) error {
	f.failed = true
	f.job.Status = domain.JobFailed
	f.job.LastErrorCode = code
	f.job.LastErrorMessage = msg
	f.job.FinishedAt = &now
	return nil
}
func (f *fakeJobs) ScheduleRetry(_ context.Context, _ uint64, next time.Time, code, msg string) error {
	f.retried = true
	f.job.Status = domain.JobPending
	f.job.NextAttemptAt = next
	f.job.LastErrorCode = code
	f.job.LastErrorMessage = msg
	return nil
}
func (f *fakeJobs) RequeueStale(context.Context, time.Time) (int64, error) { return 0, nil }

type fakeAttempts struct{ items []*domain.Attempt }

func (f *fakeAttempts) CreateAttempt(_ context.Context, a *domain.Attempt) error {
	f.items = append(f.items, a)
	return nil
}
func (f *fakeAttempts) ListByJobID(context.Context, uint64) ([]*domain.Attempt, error) {
	return f.items, nil
}

type fakeChannels struct {
	snap *channelport.Snapshot
	err  error
}

func (f *fakeChannels) GetSnapshot(context.Context, string, string) (*channelport.Snapshot, error) {
	return f.snap, f.err
}
func (f *fakeChannels) GetSnapshotByID(context.Context, uint64) (*channelport.Snapshot, error) {
	return f.snap, f.err
}

type fakeTemplates struct {
	content string
	err     error
}

func (f *fakeTemplates) RenderByID(context.Context, string, string, map[string]any) (string, error) {
	return f.content, f.err
}
func (f *fakeTemplates) RenderText(_ context.Context, content string, _ map[string]any) (string, error) {
	return content, nil
}

func newApp(jobs *fakeJobs, attempts *fakeAttempts, ch *fakeChannels, tpl *fakeTemplates, n port.Notifier) *App {
	return New(jobs, attempts, ch, tpl, n, id.NewULID(), clock.System{}, domain.RetryPolicy{
		MaxAttempts: 3, Base: time.Second, Max: time.Minute,
	})
}

func enabledChannel() *channelport.Snapshot {
	return &channelport.Snapshot{ID: 1, PublicID: "01JC", OwnerID: "u1", Type: "webhook", Status: "enabled",
		Config: map[string]any{"url": "https://x"}, Secret: map[string]any{"secret": "s3"}}
}

func TestEnqueueSuccess(t *testing.T) {
	jobs := &fakeJobs{}
	attempts := &fakeAttempts{}
	ch := &fakeChannels{snap: enabledChannel()}
	tpl := &fakeTemplates{content: "hello"}
	a := newApp(jobs, attempts, ch, tpl, notifier.NewNoop())
	dto, err := a.Enqueue(context.Background(), EnqueueCommand{
		OwnerID: "u1", ChannelID: "01JC", TemplateID: "01JT", Variables: map[string]any{},
	})
	require.NoError(t, err)
	require.Equal(t, string(domain.JobPending), dto.Status)
	require.Equal(t, "hello", jobs.job.Payload.Content)
}

func TestEnqueueRejectsDisabledChannel(t *testing.T) {
	ch := &fakeChannels{snap: enabledChannel()}
	ch.snap.Status = "archived"
	a := newApp(&fakeJobs{}, &fakeAttempts{}, ch, &fakeTemplates{}, notifier.NewNoop())
	_, err := a.Enqueue(context.Background(), EnqueueCommand{OwnerID: "u1", ChannelID: "01JC", TemplateID: "01JT"})
	require.Equal(t, kerrors.CodeChannelDisabled, kerrors.CodeOf(err))
}

func processingJob(maxAttempts int) *domain.Job {
	now := time.Now().UTC()
	j := domain.NewJob("01J", "u1", 1, "", domain.Payload{Content: "hi", Format: "text"}, maxAttempts, now)
	j.ID = 1
	_ = j.MarkProcessing(now)
	return j
}

func TestProcessSuccess(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	attempts := &fakeAttempts{}
	n := notifier.NewNoop()
	a := newApp(jobs, attempts, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n)
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.True(t, jobs.succeeded)
	require.Len(t, attempts.items, 1)
	require.Equal(t, domain.AttemptSuccess, attempts.items[0].Status)
	require.Equal(t, 1, n.Count())
}

func TestProcessRetriesAndFails(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	attempts := &fakeAttempts{}
	n := notifier.NewNoop()
	n.Result = port.Result{StatusCode: 500, Body: "boom"}
	a := newApp(jobs, attempts, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n)
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.True(t, jobs.retried)
	require.Len(t, attempts.items, 1)
	require.Equal(t, domain.AttemptFailed, attempts.items[0].Status)

	jobs2 := &fakeJobs{job: processingJob(1)}
	attempts2 := &fakeAttempts{}
	a2 := newApp(jobs2, attempts2, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n)
	require.NoError(t, a2.ProcessJob(context.Background(), 1))
	require.True(t, jobs2.failed)
}

// 通道读取瞬态错误（DB/解密）不得把 job 判终态：返回错误留待陈旧回收重试。
func TestProcessChannelLookupTransientErrorNotTerminal(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	attempts := &fakeAttempts{}
	ch := &fakeChannels{err: errors.New("db temporarily unavailable")}
	a := newApp(jobs, attempts, ch, &fakeTemplates{}, notifier.NewNoop())
	err := a.ProcessJob(context.Background(), 1)
	require.Error(t, err)
	require.False(t, jobs.failed)
	require.False(t, jobs.retried)
	require.False(t, jobs.succeeded)
	require.Empty(t, attempts.items)
}

// 插件漏填 status_code（0）不得被当作 2xx 成功。
func TestProcessZeroStatusIsFailure(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	n := notifier.NewNoop()
	n.Result = port.Result{} // StatusCode 0, err nil
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n)
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.True(t, jobs.failed)
	require.False(t, jobs.succeeded)
}

func TestProcessDoesNotRetry4xx(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	n := notifier.NewNoop()
	n.Result = port.Result{StatusCode: 400, Body: "bad request"}
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n)
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.True(t, jobs.failed)
	require.False(t, jobs.retried)
}

func TestGetDetail(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	attempts := &fakeAttempts{}
	n := notifier.NewNoop()
	a := newApp(jobs, attempts, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n)
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	detail, err := a.Get(context.Background(), "u1", "01J")
	require.NoError(t, err)
	require.Len(t, detail.Attempts, 1)
}

// 幂等键：同键第二次入队回放已有 job（重试安全的集成方语义）
func TestIdempotencyReplaysExistingJob(t *testing.T) {
	jobs := &fakeJobs{byIdem: map[struct {
		ch  uint64
		key string
	}]*domain.Job{}}
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{content: "hi"}, notifier.NewNoop())
	j1, err := a.Enqueue(context.Background(), EnqueueCommand{
		OwnerID: "u1", ChannelID: "01JC", TemplateID: "01T", Variables: map[string]any{"v": "first"}, IdempotencyKey: "idem-1",
	})
	require.NoError(t, err)
	j2, err := a.Enqueue(context.Background(), EnqueueCommand{
		OwnerID: "u1", ChannelID: "01JC", TemplateID: "01T", Variables: map[string]any{"v": "second"}, IdempotencyKey: "idem-1",
	})
	require.NoError(t, err)
	require.Equal(t, j1.ID, j2.ID, "same key replays the same job, content ignored on replay")
	require.Len(t, jobs.byIdem, 1, "only one job created")
}

func TestEnqueueValidatesInputs(t *testing.T) {
	jobs := &fakeJobs{}
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()},
		&fakeTemplates{content: "hi"}, notifier.NewNoop())
	_, err := a.Enqueue(context.Background(), EnqueueCommand{OwnerID: "u1", ChannelID: "", TemplateID: "01JT"})
	require.Equal(t, kerrors.CodeInvalidArgument, kerrors.CodeOf(err))
	_, err = a.Enqueue(context.Background(), EnqueueCommand{OwnerID: "u1", ChannelID: "01JC", TemplateID: "01JT",
		IdempotencyKey: strings.Repeat("k", 129)})
	require.Equal(t, kerrors.CodeInvalidArgument, kerrors.CodeOf(err))
	_, err = a.QuickEnqueue(context.Background(), "u1", "01JC", "   ")
	require.Equal(t, kerrors.CodeInvalidArgument, kerrors.CodeOf(err))
	_, err = a.QuickEnqueue(context.Background(), "u1", "", "body")
	require.Equal(t, kerrors.CodeInvalidArgument, kerrors.CodeOf(err))

	// 模板渲染出空白内容同样拒绝入队
	blank := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()},
		&fakeTemplates{content: "  \n"}, notifier.NewNoop())
	_, err = blank.Enqueue(context.Background(), EnqueueCommand{OwnerID: "u1", ChannelID: "01JC", TemplateID: "01JT"})
	require.Equal(t, kerrors.CodeInvalidArgument, kerrors.CodeOf(err))
}

type panicTerminal struct{}

func (panicTerminal) OnSendTerminal(context.Context, *domain.Job) { panic("hook boom") }

func TestTerminalHookPanicDoesNotBreakDelivery(t *testing.T) {
	jobs := &fakeJobs{job: processingJob(3)}
	n := notifier.NewNoop()
	n.Result = port.Result{StatusCode: 200}
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n).
		WithTerminalHook(panicTerminal{})
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.True(t, jobs.succeeded)
}

func TestQuickEnqueueRejectsDisabledChannel(t *testing.T) {
	ch := &fakeChannels{snap: enabledChannel()}
	ch.snap.Status = "archived"
	a := newApp(&fakeJobs{}, &fakeAttempts{}, ch, &fakeTemplates{}, notifier.NewNoop())
	_, err := a.QuickEnqueue(context.Background(), "u1", "01JC", "hi")
	require.Equal(t, kerrors.CodeChannelDisabled, kerrors.CodeOf(err))
}

type fakeMedia struct {
	called    bool
	owner, id string
	err       error
}

func (f *fakeMedia) ResolveBase64(_ context.Context, owner, id string) (string, string, string, error) {
	f.called, f.owner, f.id = true, owner, id
	if f.err != nil {
		return "", "", "", f.err
	}
	return "QUJD", "a.png", "image/png", nil
}

func TestEnqueueAndQuickWithMedia(t *testing.T) {
	jobs := &fakeJobs{}
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()},
		&fakeTemplates{content: "hi"}, notifier.NewNoop())
	m := &fakeMedia{}
	a.WithMediaResolver(m)

	_, err := a.Enqueue(context.Background(), EnqueueCommand{
		OwnerID: "u1", ChannelID: "01JC", TemplateID: "01JT", MediaID: "01M",
	})
	require.NoError(t, err)
	require.True(t, m.called)
	require.Equal(t, "u1", m.owner)
	require.Equal(t, "01M", m.id)
	require.Equal(t, "QUJD", jobs.job.Payload.Metadata["media_base64"])
	require.Equal(t, "a.png", jobs.job.Payload.Metadata["media_name"])
	require.Equal(t, "image/png", jobs.job.Payload.Metadata["media_content_type"])

	// QuickEnqueueMedia 同样注入；内部 QuickEnqueue 不带媒体
	_, err = a.QuickEnqueueMedia(context.Background(), "u1", "01JC", "body", "01M")
	require.NoError(t, err)
	require.Equal(t, "QUJD", jobs.job.Payload.Metadata["media_base64"])

	_, err = a.QuickEnqueue(context.Background(), "u1", "01JC", "body2")
	require.NoError(t, err)
	require.Nil(t, jobs.job.Payload.Metadata, "内部链路不带媒体")

	// resolver 失败 → 错误透出，不入队
	fail := newApp(&fakeJobs{}, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()},
		&fakeTemplates{content: "hi"}, notifier.NewNoop())
	fail.WithMediaResolver(&fakeMedia{err: errBoom})
	_, err = fail.Enqueue(context.Background(), EnqueueCommand{
		OwnerID: "u1", ChannelID: "01JC", TemplateID: "01JT", MediaID: "01M",
	})
	require.ErrorContains(t, err, "boom")
}

var errBoom = errors.New("boom")

type fakeTerminal struct {
	events []*domain.Job
}

func (f *fakeTerminal) OnSendTerminal(_ context.Context, j *domain.Job) {
	f.events = append(f.events, j)
}

func TestProcessChannelUnavailableFailsAndNotifies(t *testing.T) {
	// 投递瞬间通道被归档/删除：attempt(channel_unavailable) + MarkFailed + 终态钩子
	jobs := &fakeJobs{job: processingJob(3)}
	attempts := &fakeAttempts{}
	ch := &fakeChannels{snap: enabledChannel()}
	ch.snap.Status = "archived"
	n := notifier.NewNoop()
	term := &fakeTerminal{}
	a := newApp(jobs, attempts, ch, &fakeTemplates{}, n).WithTerminalHook(term)

	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.True(t, jobs.failed, "channel unavailable is terminal, not retried")
	require.False(t, jobs.retried)
	require.Len(t, attempts.items, 1)
	require.Equal(t, domain.AttemptFailed, attempts.items[0].Status)
	require.Equal(t, "channel_unavailable", attempts.items[0].ErrorCode)
	require.Empty(t, n.Result.Body, "no send attempted")
	require.Len(t, term.events, 1, "terminal hook must fire for channel_unavailable")
	require.Equal(t, domain.JobFailed, term.events[0].Status)
}

func TestProcessTerminalHookSuccessAndFailure(t *testing.T) {
	// 成功终态 → 钩子收到 succeeded
	jobs := &fakeJobs{job: processingJob(3)}
	n := notifier.NewNoop()
	n.Result = port.Result{StatusCode: 200}
	term := &fakeTerminal{}
	a := newApp(jobs, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n).
		WithTerminalHook(term)
	require.NoError(t, a.ProcessJob(context.Background(), 1))
	require.Len(t, term.events, 1)
	require.Equal(t, domain.JobSucceeded, term.events[0].Status)

	// 4xx 终态失败 → 钩子收到 failed
	jobs2 := &fakeJobs{job: processingJob(1)}
	n2 := notifier.NewNoop()
	n2.Result = port.Result{StatusCode: 400, Body: "bad"}
	term2 := &fakeTerminal{}
	a2 := newApp(jobs2, &fakeAttempts{}, &fakeChannels{snap: enabledChannel()}, &fakeTemplates{}, n2).
		WithTerminalHook(term2)
	require.NoError(t, a2.ProcessJob(context.Background(), 1))
	require.Len(t, term2.events, 1)
	require.Equal(t, domain.JobFailed, term2.events[0].Status)
}

func TestTruncateIsUTF8Safe(t *testing.T) {
	// CJK 3 字节/字符、emoji 4 字节：字节中点截断不得产出无效 UTF-8
	for _, s := range []string{
		strings.Repeat("告警", 300),     // 3-byte runes, 1800 bytes
		strings.Repeat("🐙", 300),      // 4-byte runes, 1200 bytes
		strings.Repeat("a告警b🐙c", 200), // mixed
	} {
		out := truncate(s, 512)
		require.True(t, utf8.ValidString(out), "truncate must not split a rune")
		require.LessOrEqual(t, len(out), 512)
		require.NotEmpty(t, out)
	}
	// 小于上限原样返回；短串不变
	require.Equal(t, "告警", truncate("告警", 512))
	require.Equal(t, "ab", truncate("abc", 2))
}
