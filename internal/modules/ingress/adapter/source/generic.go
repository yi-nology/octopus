package source

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

// Generic 通用事件源：任意 JSON 对象或纯文本 → 统一 Event。
// 供自定义脚本 / CI / 内部服务直接推送；ntfy、Slack webhook 方言在传输层
// 翻译成同形 JSON 后也走这条语义（Event.Source 保留方言名以便规则区分）。
type Generic struct{}

func (Generic) Source() string { return "generic" }

func (Generic) Parse(raw []byte) (domain.Event, error) {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 {
		return domain.Event{}, fmt.Errorf("empty payload")
	}
	if trim[0] == '{' {
		return parseGenericJSON(trim)
	}
	if trim[0] == '[' {
		return domain.Event{}, fmt.Errorf("payload must be a JSON object, not an array")
	}
	return parseGenericText(trim), nil
}

func parseGenericJSON(raw []byte) (domain.Event, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return domain.Event{}, fmt.Errorf("invalid json payload: %w", err)
	}

	title := firstNonEmpty(anyStr(m["title"]), anyStr(m["subject"]), anyStr(m["name"]))
	message := firstNonEmpty(anyStr(m["message"]), anyStr(m["body"]),
		anyStr(m["description"]), anyStr(m["text"]))
	if title == "" {
		title = firstNonEmpty(firstLine(message), "事件通知")
	}

	status := domain.StatusFiring
	switch strings.ToLower(anyStr(m["status"])) {
	case "resolved", "ok", "success", "closed", "recovered":
		status = domain.StatusResolved
	}

	labels := map[string]string{}
	if lm, ok := m["labels"].(map[string]any); ok {
		for k, v := range lm {
			labels[k] = anyStr(v)
		}
	}

	severity := normalizeSeverity(anyStr(m["severity"]))
	if severity == "" {
		severity = normalizeSeverity(labels["severity"])
	}
	if status == domain.StatusResolved {
		severity = ""
	}

	// vars = 顶层标量字段 + labels + 显式 vars 对象（模板/规则 expr 都能用）
	vars := map[string]string{}
	for k, v := range m {
		switch v.(type) {
		case string, bool, float64:
			vars[k] = anyStr(v)
		}
	}
	for k, v := range labels {
		vars[k] = v
	}
	if vm, ok := m["vars"].(map[string]any); ok {
		for k, v := range vm {
			vars[k] = anyStr(v)
		}
	}
	vars["title"] = title
	if message != "" {
		vars["message"] = message
	}
	vars["status"] = string(status)
	if severity != "" {
		vars["severity"] = severity
	}

	return domain.Event{
		Source: "generic", Status: status, Severity: severity, Title: title,
		Labels: labels, Vars: vars,
		Fingerprint:     fingerprintOf(title, message, labels),
		DefaultTemplate: domain.DefaultEventTemplate,
	}, nil
}

func parseGenericText(raw []byte) domain.Event {
	message := string(raw)
	title := firstLine(message)
	if title == "" {
		title = "事件通知"
	}
	if runes := []rune(title); len(runes) > 120 {
		title = string(runes[:120])
	}
	return domain.Event{
		Source: "generic", Status: domain.StatusFiring, Severity: "info", Title: title,
		Labels:          map[string]string{},
		Vars:            map[string]string{"title": title, "message": message, "status": "firing", "severity": "info"},
		Fingerprint:     fingerprintOf(title, message, nil),
		DefaultTemplate: domain.DefaultEventTemplate,
	}
}

// normalizeSeverity 事件级别归一化（未知值一律 info；resolved 语义由调用方处理）。
func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "crit", "fatal", "urgent", "max":
		return "critical"
	case "warning", "warn", "error", "high":
		return "warning"
	case "info", "normal", "low", "default", "":
		return "info"
	default:
		return "info"
	}
}

func fingerprintOf(title, message string, labels map[string]string) string {
	raw, _ := json.Marshal(struct {
		Title   string            `json:"title"`
		Message string            `json:"message"`
		Labels  map[string]string `json:"labels"`
	}{title, message, labels})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func anyStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		// JSON 数字统一走 float64：整数值去掉尾零
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%g", t)
	default:
		return fmt.Sprint(t)
	}
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
