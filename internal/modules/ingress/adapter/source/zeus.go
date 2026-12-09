package source

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
)

// Zeus 解析 zeus task 平台的任务告警推送（notify.octopus_url）。
type Zeus struct{}

func (Zeus) Source() string { return "zeus" }

type zeusPayload struct {
	Source string   `json:"source"`
	Event  string   `json:"event"`
	Task   zeusTask `json:"task"`
	Run    zeusRun  `json:"run"`
}

type zeusTask struct {
	Name string `json:"name"`
	ID   any    `json:"id"`
	Cron string `json:"cron"`
	URL  string `json:"url"`
}

type zeusRun struct {
	ID                  string `json:"id"`
	Error               string `json:"error"`
	HTTPStatus          any    `json:"http_status"`
	DurationMS          any    `json:"duration_ms"`
	ConsecutiveFailures any    `json:"consecutive_failures"`
}

func (Zeus) Parse(raw []byte) (domain.Event, error) {
	var p zeusPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, fmt.Errorf("invalid zeus payload: %w", err)
	}
	taskID := anyToString(p.Task.ID)
	title := p.Task.Name
	if title == "" {
		title = "zeus task " + taskID
	}
	if p.Event != "" {
		title = p.Event + " " + title
	}
	vars := map[string]string{
		"source": "zeus", "event": p.Event, "title": title,
		"taskName": p.Task.Name, "taskId": taskID, "taskCron": p.Task.Cron, "taskUrl": p.Task.URL,
		"runId": p.Run.ID, "error": p.Run.Error,
		"httpStatus":          anyToString(p.Run.HTTPStatus),
		"durationMs":          anyToString(p.Run.DurationMS),
		"consecutiveFailures": anyToString(p.Run.ConsecutiveFailures),
	}
	sum := sha256.Sum256([]byte("zeus:" + taskID))
	return domain.Event{
		Source: "zeus", Status: domain.StatusFiring, Severity: "error",
		Title: title, Fingerprint: hex.EncodeToString(sum[:]),
		Labels: map[string]string{"event": p.Event, "taskId": taskID},
		Vars:   vars, DefaultTemplate: DefaultZeusTemplate,
	}, nil
}

func anyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		return fmt.Sprintf("%v", t)
	}
}
