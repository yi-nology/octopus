package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/inbox/domain"
	"github.com/yi-nology/octopus/internal/modules/inbox/port"
	ingressdomain "github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

type fakeItems struct {
	items    []*domain.Item
	read     []string
	digested [][]uint64
}

func newFakeItems() *fakeItems { return &fakeItems{} }

func (f *fakeItems) Create(_ context.Context, i *domain.Item) error {
	i.ID = uint64(len(f.items) + 1)
	f.items = append(f.items, i)
	return nil
}
func (f *fakeItems) GetByPublicID(context.Context, string, string) (*domain.Item, error) {
	return nil, domain.ErrNotFound
}
func (f *fakeItems) List(context.Context, port.ItemFilter) ([]*domain.Item, int64, error) {
	return f.items, int64(len(f.items)), nil
}
func (f *fakeItems) UnreadCount(_ context.Context, ownerID string) (int64, error) {
	n := int64(0)
	for _, i := range f.items {
		if i.OwnerID == ownerID && i.ReadAt == nil {
			n++
		}
	}
	return n, nil
}
func (f *fakeItems) Read(_ context.Context, ownerID string, publicIDs []string, all bool, now time.Time) (int64, error) {
	n := int64(0)
	for _, i := range f.items {
		if i.OwnerID != ownerID || i.ReadAt != nil {
			continue
		}
		if all || contains(publicIDs, i.PublicID) {
			at := now
			i.ReadAt = &at
			n++
		}
	}
	f.read = append(f.read, "read")
	return n, nil
}
func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
func (f *fakeItems) Undigested(_ context.Context, ownerID string, cutoff time.Time, limit int) ([]*domain.Item, error) {
	var out []*domain.Item
	for _, i := range f.items {
		if i.OwnerID == ownerID && i.DigestedAt == nil && i.CreatedAt.After(cutoff) {
			out = append(out, i)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
func (f *fakeItems) MarkDigested(_ context.Context, ownerID string, ids []uint64, now time.Time) error {
	for _, i := range f.items {
		for _, id := range ids {
			if i.ID == id {
				at := now
				i.DigestedAt = &at
			}
		}
	}
	f.digested = append(f.digested, ids)
	return nil
}

type fakeDigests struct{ configs []*domain.DigestConfig }

func (f *fakeDigests) Create(_ context.Context, c *domain.DigestConfig) error {
	c.ID = uint64(len(f.configs) + 1)
	f.configs = append(f.configs, c)
	return nil
}
func (f *fakeDigests) Update(context.Context, *domain.DigestConfig) error { return nil }
func (f *fakeDigests) GetByPublicID(context.Context, string, string) (*domain.DigestConfig, error) {
	return nil, domain.ErrNotFound
}
func (f *fakeDigests) List(context.Context, string, bool, int, int) ([]*domain.DigestConfig, int64, error) {
	return nil, 0, nil
}
func (f *fakeDigests) Delete(context.Context, string, string) error { return nil }
func (f *fakeDigests) DueConfigs(_ context.Context, now time.Time, _ int) ([]*domain.DigestConfig, error) {
	var out []*domain.DigestConfig
	for _, c := range f.configs {
		if c.Due(now) {
			out = append(out, c)
		}
	}
	return out, nil
}
func (f *fakeDigests) MarkRun(_ context.Context, id uint64, now time.Time) error {
	for _, c := range f.configs {
		if c.ID == id {
			at := now
			c.LastDigestAt = &at
		}
	}
	return nil
}

type fakeRenderer struct{ failByID bool }

func (r fakeRenderer) RenderByID(context.Context, string, string, map[string]any) (string, error) {
	if r.failByID {
		return "", errRender{}
	}
	return "rendered-digest", nil
}
func (fakeRenderer) RenderText(_ context.Context, content string, vars map[string]any) (string, error) {
	// 极简渲染：替换 {{.key}} 占位
	out := content
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{."+k+"}}", fmt.Sprint(v))
	}
	return out, nil
}

type fakeDeliverer struct{ sent []string }

func (f *fakeDeliverer) QuickEnqueue(_ context.Context, _, _, content string) error {
	f.sent = append(f.sent, content)
	return nil
}

type kit struct {
	app   *App
	items *fakeItems
	dg    *fakeDigests
	del   *fakeDeliverer
}

func newKit() *kit {
	items := newFakeItems()
	dg := &fakeDigests{}
	del := &fakeDeliverer{}
	return &kit{app: New(items, dg, fakeRenderer{}, del, id.NewULID(), clock.System{}), items: items, dg: dg, del: del}
}

func agentEvent() ingressdomain.Event {
	return ingressdomain.Event{
		Source: "agent", Title: "needs approval", Severity: "critical",
		Vars: map[string]string{"priority": "urgent"},
	}
}

func TestRecordAndUnreadAndRead(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	k.app.Record(context.Background(), "u1", agentEvent(), "hello body", now)
	require.Len(t, k.items.items, 1)
	require.Equal(t, "urgent", k.items.items[0].Priority)
	require.Equal(t, "hello body", k.items.items[0].Content)

	n, err := k.app.UnreadCount(context.Background(), "u1")
	require.NoError(t, err)
	require.Equal(t, int64(1), n)

	res, err := k.app.List(context.Background(), "u1", true, "", "", pagination.New(1, 20))
	require.NoError(t, err)
	require.Equal(t, int64(1), res.UnreadCount)

	read, err := k.app.Read(context.Background(), "u1", []string{k.items.items[0].PublicID}, false)
	require.NoError(t, err)
	require.Equal(t, int64(1), read)

	n, _ = k.app.UnreadCount(context.Background(), "u1")
	require.Equal(t, int64(0), n)
}

func TestDigestTickAggregatesAndMarks(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	enabled := true
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "daily", ChannelID: "01JC", WindowHours: 24, Enabled: &enabled,
	})
	require.NoError(t, err)

	// 未到期（LastDigestAt 为零 → Due 立即为真？— 首跑语义：LastDigestAt nil = 到期）
	// 但无待消化行 → 空跑推进水位
	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
	require.NotNil(t, k.dg.configs[0].LastDigestAt) // 空跑推进

	// 写入 3 条未消化（水位之后）+ 1 条已消化
	base := k.dg.configs[0].LastDigestAt
	_ = base
	for i := 0; i < 3; i++ {
		k.app.Record(context.Background(), "u1", agentEvent(), "body", now.Add(time.Duration(i+1)*time.Minute))
	}
	k.app.Record(context.Background(), "u1", agentEvent(), "digested", now.Add(4*time.Minute))
	digestedAt := now
	k.items.items[3].DigestedAt = &digestedAt

	// 推进水位后未到期 → 不发送
	mark := k.dg.configs[0].LastDigestAt
	n, err = k.app.DigestTick(context.Background(), *mark, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)

	// 到期：聚合 3 条未消化 → 发送 + 标记
	n, err = k.app.DigestTick(context.Background(), mark.Add(24*time.Hour), 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Len(t, k.del.sent, 1)
	require.Contains(t, k.del.sent[0], "共 3 条")
	require.Len(t, k.items.digested, 1)
	require.Equal(t, 3, len(k.items.digested[0]))
}

// 超长事件标题/优先级按列宽字符截断，避免 MySQL 写库失败导致收件箱丢事件。
func TestRecordTruncatesLongTitleAndPriority(t *testing.T) {
	k := newKit()
	ev := ingressdomain.Event{Source: "generic", Title: strings.Repeat("标", 300), Severity: "critical"}
	ev.Vars = map[string]string{"priority": strings.Repeat("p", 30)}
	k.app.Record(context.Background(), "u1", ev, strings.Repeat("内", maxInboxContentRunes+100), time.Now().UTC())
	require.Len(t, k.items.items, 1)
	require.Equal(t, 256, len([]rune(k.items.items[0].Title)))
	require.Equal(t, 16, len([]rune(k.items.items[0].Priority)))
	require.Equal(t, maxInboxContentRunes, len([]rune(k.items.items[0].Content)))
}

func TestDigestValidationBounds(t *testing.T) {
	k := newKit()
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: strings.Repeat("n", 129), ChannelID: "01JC", WindowHours: 1,
	})
	require.Error(t, err)
	_, err = k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "d", ChannelID: "01JC", WindowHours: maxDigestWindowHours + 1,
	})
	require.Error(t, err)
}

func TestDigestDisabledNotDue(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	off := false
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "off", ChannelID: "01JC", WindowHours: 1, Enabled: &off,
	})
	require.NoError(t, err)
	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
	require.Nil(t, k.dg.configs[0].LastDigestAt)
}

func TestDigestSendFailureNotMarked(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "d", ChannelID: "01JC", WindowHours: 1,
	})
	require.NoError(t, err)
	k.app.Record(context.Background(), "u1", agentEvent(), "body", now)

	// 注入发送失败
	k.app.deliver = failDeliverer{}
	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
	require.Nil(t, k.items.items[0].DigestedAt) // 未标记
}

type failDeliverer struct{}

func (failDeliverer) QuickEnqueue(context.Context, string, string, string) error {
	return errSendFailed{}
}

type errSendFailed struct{}

func (errSendFailed) Error() string { return "send failed" }

type errRender struct{}

func (errRender) Error() string { return "template not found" }

func TestDigestEmptyTitleFallsBackToContentFirstLine(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "d", ChannelID: "01JC", WindowHours: 1,
	})
	require.NoError(t, err)
	// title 为空的裸文本事件：digest 行应回退到 content 首行
	k.app.Record(context.Background(), "u1",
		ingressdomain.Event{Source: "generic", Title: ""}, "first line here\nrest", now)

	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Len(t, k.del.sent, 1)
	require.Contains(t, k.del.sent[0], "first line here")
}

func TestDigestTruncatesBeyond50(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "d", ChannelID: "01JC", WindowHours: 1,
	})
	require.NoError(t, err)
	for i := 0; i < 60; i++ {
		k.app.Record(context.Background(), "u1", agentEvent(), "body", now.Add(time.Duration(i+1)*time.Second))
	}
	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Len(t, k.del.sent, 1)
	require.Contains(t, k.del.sent[0], "共 60 条")
	require.Contains(t, k.del.sent[0], "另有 10 条", "50 截断 + 余量提示")
	// 全部 60 条都标记消化（不只截断的 50）
	require.Len(t, k.items.digested[0], 60)
}

// 超过单批上限时不得推进水位：截断在批次外的行必须在下一 tick 继续消化，不能被永久跳过。
func TestDigestBatchOverLimitKeepsWatermark(t *testing.T) {
	k := newKit()
	now := time.Now().UTC()
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "d", ChannelID: "01JC", WindowHours: 24,
	})
	require.NoError(t, err)
	for i := 0; i < digestBatchLimit+1; i++ {
		k.app.Record(context.Background(), "u1", agentEvent(), "body", now.Add(time.Duration(i+1)*time.Millisecond))
	}

	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Nil(t, k.dg.configs[0].LastDigestAt, "truncated batch must not advance watermark")
	require.Len(t, k.items.digested[0], digestBatchLimit)

	n, err = k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.NotNil(t, k.dg.configs[0].LastDigestAt, "final partial batch advances watermark")
	require.Len(t, k.items.digested, 2)
	require.Len(t, k.items.digested[1], 1)
}

func TestDigestCustomTemplateFallbackOnRenderError(t *testing.T) {
	k := newKit()
	k.app.renderer = fakeRenderer{failByID: true}
	now := time.Now().UTC()
	// templateID 指向不存在的模板：RenderByID 报错 → 回落默认模板
	_, err := k.app.CreateDigest(context.Background(), UpsertDigestCommand{
		OwnerID: "u1", Name: "d", ChannelID: "01JC", TemplateID: "01NOPE", WindowHours: 1,
	})
	require.NoError(t, err)
	k.app.Record(context.Background(), "u1", agentEvent(), "body", now)

	n, err := k.app.DigestTick(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n, "render fallback must not drop the digest")
	require.Len(t, k.del.sent, 1)
	require.Contains(t, k.del.sent[0], "共 1 条")
}
