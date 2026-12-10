package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/modules/receive/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/receive/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

// ErrSessionNotFound 由适配层把 agent 的 not-found 归一化后返回（不向上透传内部错误）。
var ErrSessionNotFound = errors.New("agent session not found")

type SessionConfirmer interface {
	Confirm(ctx context.Context, ownerID, publicID, action, reason, operator string) (string, error)
}

type QuickSender interface {
	QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) error
}

type InboxRecorder interface {
	Record(ctx context.Context, ownerID, source, title, content string, now time.Time)
}

// Sink 把 IM 入站消息接到平台：指令 → agent 确认 + 回执；普通消息 → 站内收件箱。
type Sink struct {
	confirmer SessionConfirmer
	sender    QuickSender
	inbox     InboxRecorder
	clock     clock.Clock
	log       *slog.Logger
}

func NewSink(confirmer SessionConfirmer, sender QuickSender, inbox InboxRecorder, clk clock.Clock) *Sink {
	return &Sink{
		confirmer: confirmer, sender: sender, inbox: inbox, clock: clk,
		log: slog.Default().With("component", "receive-sink"),
	}
}

var _ port.Handler = (*Sink)(nil)

func (s *Sink) HandleInbound(ctx context.Context, ch port.Channel, msgs []botplugin.InboundMessage) {
	for _, msg := range msgs {
		content := strings.TrimSpace(msg.Content)
		if content == "" {
			continue
		}
		if cmd, ok := domain.ParseCommand(content); ok {
			s.handleCommand(ctx, ch, msg, cmd)
			continue
		}
		s.recordInbox(ctx, ch, msg, content)
	}
}

func (s *Sink) handleCommand(ctx context.Context, ch port.Channel, msg botplugin.InboundMessage, cmd domain.Command) {
	operator := firstNonEmpty(msg.FromName, msg.FromID, "im")
	reply, err := s.confirmer.Confirm(ctx, ch.OwnerID, cmd.SessionID, string(cmd.Action), cmd.Reason, operator)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			reply = "会话不存在或已失效：" + cmd.SessionID
		} else {
			s.log.Warn("im confirm failed", "channel", ch.PublicID, "session", cmd.SessionID, "error", err)
			reply = "操作失败，请稍后重试"
		}
	}
	if reply == "" {
		return
	}
	if err := s.sender.QuickEnqueue(ctx, ch.OwnerID, ch.PublicID, reply); err != nil {
		s.log.Warn("im reply enqueue failed", "channel", ch.PublicID, "error", err)
	}
}

func (s *Sink) recordInbox(ctx context.Context, ch port.Channel, msg botplugin.InboundMessage, content string) {
	title := firstNonEmpty(msg.FromName, msg.FromID, "IM 消息")
	s.inbox.Record(ctx, ch.OwnerID, ch.Type, title, content, s.clock.Now())
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
