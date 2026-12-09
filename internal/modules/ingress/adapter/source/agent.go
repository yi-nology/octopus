package source

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

// Agent 解析智能体平台通知推送（zcode/codex/cc/kimi/opencode/mimo）。
type Agent struct{}

func (Agent) Source() string { return "agent" }

type agentPayload struct {
	Source    string         `json:"source"`
	Agent     string         `json:"agent"`
	Event     string         `json:"event"`
	SessionID string         `json:"session_id"`
	Title     string         `json:"title"`
	Message   string         `json:"message"`
	Project   string         `json:"project"`
	Branch    string         `json:"branch"`
	Model     string         `json:"model"`
	Priority  string         `json:"priority"`
	Extra     map[string]any `json:"extra"`
}

func (Agent) Parse(raw []byte) (domain.Event, error) {
	var p agentPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, fmt.Errorf("invalid agent payload: %w", err)
	}
	status := domain.StatusFiring
	switch strings.ToLower(p.Event) {
	case "session_end", "task_complete":
		status = domain.StatusResolved
	}
	title := firstNonEmpty(p.Title, fmt.Sprintf("[%s] %s", p.Agent, p.Event))
	vars := map[string]string{
		"source": "agent", "agent": p.Agent, "event": p.Event, "eventText": p.Event,
		"title": title, "message": p.Message, "sessionId": p.SessionID,
		"project": p.Project, "branch": p.Branch, "model": p.Model, "priority": p.Priority,
	}
	for k, v := range p.Extra {
		vars[k] = anyToString(v)
	}
	// resolved 事件也可能有关联工单；指纹优先 session，其次 hash
	fpKey := p.SessionID
	if fpKey == "" {
		fpKey = p.Agent + "|" + p.Event + "|" + p.Title
	}
	sum := sha256.Sum256([]byte("agent:" + fpKey))
	return domain.Event{
		Source: "agent", Status: status,
		Severity: severityFromPriority(p.Priority, status),
		Title:    title, Fingerprint: hex.EncodeToString(sum[:]),
		Labels: map[string]string{"agent": p.Agent, "event": p.Event},
		Vars:   vars, DefaultTemplate: DefaultAgentTemplate,
	}, nil
}

func severityFromPriority(priority string, status domain.Status) string {
	if status == domain.StatusResolved {
		return ""
	}
	switch priority {
	case "urgent":
		return "critical"
	case "normal":
		return "warning"
	default:
		return "info"
	}
}
