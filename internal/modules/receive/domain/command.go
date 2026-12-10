package domain

import (
	"regexp"
	"strings"
)

// CommandAction 与 agent 会话确认动作同形（approve/deny/done）。
type CommandAction string

const (
	ActionApprove CommandAction = "approve"
	ActionDeny    CommandAction = "deny"
	ActionDone    CommandAction = "done"
)

// Command 是 IM 指令：ok/approve、deny、done 后跟 agent 会话 public_id。
type Command struct {
	Action    CommandAction
	SessionID string
	Reason    string
}

// ULID：26 位 Crockford base32（不含 I/L/O/U），大小写不敏感输入。
var ulidRE = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{26}$`)

// ParseCommand 解析 IM 文本指令；非指令返回 ok=false。
// 规则：首 token（允许 / 前缀）为 ok|approve|deny|done，第二 token 必须是 ULID。
func ParseCommand(text string) (Command, bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 {
		return Command{}, false
	}
	verb := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	var action CommandAction
	switch verb {
	case "ok", "approve":
		action = ActionApprove
	case "deny":
		action = ActionDeny
	case "done":
		action = ActionDone
	default:
		return Command{}, false
	}
	session := fields[1]
	if !ulidRE.MatchString(session) {
		return Command{}, false
	}
	return Command{
		Action:    action,
		SessionID: strings.ToUpper(session),
		Reason:    strings.TrimSpace(strings.Join(fields[2:], " ")),
	}, true
}
