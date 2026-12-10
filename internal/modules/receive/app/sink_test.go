package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/modules/receive/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

const testULID = "01JG8Z3W5V7Q8M9N0P1R2S3T4V"

type confirmCall struct {
	ownerID  string
	publicID string
	action   string
	reason   string
	operator string
}

type fakeConfirmer struct {
	calls []confirmCall
	reply string
	err   error
}

func (f *fakeConfirmer) Confirm(_ context.Context, ownerID, publicID, action, reason, operator string) (string, error) {
	f.calls = append(f.calls, confirmCall{ownerID, publicID, action, reason, operator})
	return f.reply, f.err
}

type fakeSender struct {
	ownerID string
	channel string
	msgs    []string
}

func (f *fakeSender) QuickEnqueue(_ context.Context, ownerID, channelPublicID, content string) error {
	f.ownerID, f.channel = ownerID, channelPublicID
	f.msgs = append(f.msgs, content)
	return nil
}

type fakeInbox struct {
	ownerID string
	source  string
	title   string
	content string
	now     time.Time
}

func (f *fakeInbox) Record(_ context.Context, ownerID, source, title, content string, now time.Time) {
	f.ownerID, f.source, f.title, f.content, f.now = ownerID, source, title, content, now
}

func newSink(conf *fakeConfirmer) (*Sink, *fakeSender, *fakeInbox) {
	sender := &fakeSender{}
	inbox := &fakeInbox{}
	return NewSink(conf, sender, inbox, clock.System{}), sender, inbox
}

func TestSinkApproveCommand(t *testing.T) {
	conf := &fakeConfirmer{reply: "✅ 已确认 会话 " + testULID + "（by Murphy）"}
	sink, sender, inbox := newSink(conf)
	ch := port.Channel{PublicID: "01CHANNEL", OwnerID: "u1", Type: "telegram"}

	sink.HandleInbound(context.Background(), ch, []botplugin.InboundMessage{{
		ChatID: "c1", FromID: "42", FromName: "Murphy", Content: "ok " + testULID,
	}})

	require.Len(t, conf.calls, 1)
	require.Equal(t, confirmCall{"u1", testULID, "approve", "", "Murphy"}, conf.calls[0])
	require.Equal(t, []string{conf.reply}, sender.msgs)
	require.Equal(t, "01CHANNEL", sender.channel)
	require.Empty(t, inbox.content)
}

func TestSinkDenyCommandWithReason(t *testing.T) {
	conf := &fakeConfirmer{reply: "❌ 已拒绝"}
	sink, sender, _ := newSink(conf)
	ch := port.Channel{PublicID: "01CHANNEL", OwnerID: "u1", Type: "telegram"}

	sink.HandleInbound(context.Background(), ch, []botplugin.InboundMessage{{
		FromID: "42", Content: "deny " + testULID + " 风险高",
	}})

	require.Len(t, conf.calls, 1)
	require.Equal(t, "deny", conf.calls[0].action)
	require.Equal(t, "风险高", conf.calls[0].reason)
	require.Equal(t, "42", conf.calls[0].operator)
	require.Len(t, sender.msgs, 1)
}

func TestSinkSessionNotFoundReply(t *testing.T) {
	conf := &fakeConfirmer{err: ErrSessionNotFound}
	sink, sender, _ := newSink(conf)
	ch := port.Channel{PublicID: "01CHANNEL", OwnerID: "u1", Type: "telegram"}

	sink.HandleInbound(context.Background(), ch, []botplugin.InboundMessage{{
		FromName: "Murphy", Content: "done " + testULID,
	}})

	require.Len(t, sender.msgs, 1)
	require.Contains(t, sender.msgs[0], "会话不存在或已失效")
}

func TestSinkInternalErrorHidesDetail(t *testing.T) {
	conf := &fakeConfirmer{err: context.DeadlineExceeded}
	sink, sender, _ := newSink(conf)
	ch := port.Channel{PublicID: "01CHANNEL", OwnerID: "u1", Type: "telegram"}

	sink.HandleInbound(context.Background(), ch, []botplugin.InboundMessage{{
		FromName: "Murphy", Content: "ok " + testULID,
	}})

	require.Equal(t, []string{"操作失败，请稍后重试"}, sender.msgs)
}

func TestSinkPlainMessageGoesToInbox(t *testing.T) {
	conf := &fakeConfirmer{reply: "unused"}
	sink, sender, inbox := newSink(conf)
	ch := port.Channel{PublicID: "01CHANNEL", OwnerID: "u1", Type: "wecom_bot"}

	sink.HandleInbound(context.Background(), ch, []botplugin.InboundMessage{{
		FromName: "Alice", Content: "今天的发布取消了吗？",
	}})

	require.Empty(t, conf.calls)
	require.Empty(t, sender.msgs)
	require.Equal(t, "u1", inbox.ownerID)
	require.Equal(t, "wecom_bot", inbox.source)
	require.Equal(t, "Alice", inbox.title)
	require.Equal(t, "今天的发布取消了吗？", inbox.content)
	require.False(t, inbox.now.IsZero())
}

func TestSinkSkipsEmptyAndHandlesBatch(t *testing.T) {
	conf := &fakeConfirmer{reply: "ok"}
	sink, sender, inbox := newSink(conf)
	ch := port.Channel{PublicID: "01CHANNEL", OwnerID: "u1", Type: "telegram"}

	sink.HandleInbound(context.Background(), ch, []botplugin.InboundMessage{
		{Content: "   "},
		{FromName: "A", Content: "第一条"},
		{FromName: "B", Content: "ok " + testULID},
	})

	require.Equal(t, "第一条", inbox.content)
	require.Len(t, sender.msgs, 1)
}
