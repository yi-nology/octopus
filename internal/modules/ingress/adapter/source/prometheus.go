package source

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

// Prometheus 兼容 alertmanager v4 与 grafana flavored webhook。
type Prometheus struct{}

func (Prometheus) Source() string { return "prometheus" }

type amPayload struct {
	Version           string            `json:"version"`
	GroupKey          string            `json:"groupKey"`
	Receiver          string            `json:"receiver"`
	Status            string            `json:"status"`
	ExternalURL       string            `json:"externalURL"`
	Title             string            `json:"title"`
	Message           string            `json:"message"`
	State             string            `json:"state"`
	CommonLabels      map[string]string `json:"commonLabels"`
	CommonAnnotations map[string]string `json:"commonAnnotations"`
	Alerts            []amAlert         `json:"alerts"`
}

type amAlert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	StartsAt     string            `json:"startsAt"`
	EndsAt       string            `json:"endsAt"`
	GeneratorURL string            `json:"generatorURL"`
	Fingerprint  string            `json:"fingerprint"`
}

func (Prometheus) Parse(raw []byte) (domain.Event, error) {
	var p amPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, fmt.Errorf("invalid prometheus payload: %w", err)
	}
	status := domain.StatusFiring
	if strings.EqualFold(p.Status, "resolved") {
		status = domain.StatusResolved
	}

	labels := map[string]string{}
	annotations := map[string]string{}
	vars := map[string]string{}
	for k, v := range p.CommonLabels {
		labels[k] = v
		vars[k] = v
	}
	for k, v := range p.CommonAnnotations {
		vars[k] = v
	}

	var first *amAlert
	firing, resolved := 0, 0
	var details strings.Builder
	for i := range p.Alerts {
		a := &p.Alerts[i]
		st := strings.ToLower(a.Status)
		if st == "firing" {
			firing++
		} else {
			resolved++
		}
		if first == nil {
			first = a
		}
		for k, v := range a.Labels {
			if _, exists := labels[k]; !exists {
				labels[k] = v
			}
			vars[k] = v
		}
		for k, v := range a.Annotations {
			vars[k] = v
			annotations[k] = v
		}
		details.WriteString(fmt.Sprintf("- [%s] %s: %s\n",
			firstNonEmpty(st, "firing"),
			a.Labels["alertname"],
			firstNonEmpty(a.Annotations["summary"], a.Annotations["description"], "-")))
	}

	severity := ""
	alertname := ""
	if first != nil {
		severity = first.Labels["severity"]
		alertname = first.Labels["alertname"]
	}
	title := firstNonEmpty(p.Title, fmt.Sprintf("%s %s", status, alertname))
	if alertname != "" {
		vars["alertname"] = alertname
	}
	vars["status"] = string(status)
	vars["severity"] = severity
	vars["title"] = title
	vars["alertCount"] = itoa(len(p.Alerts))
	vars["firingCount"] = itoa(firing)
	vars["resolvedCount"] = itoa(resolved)
	vars["summary"] = firstNonEmpty(first.getAnnotation("summary"), annotations["summary"], p.Message)
	vars["description"] = firstNonEmpty(first.getAnnotation("description"), annotations["description"])
	vars["generatorURL"] = firstNonEmpty(first.getGenerator(), "")
	vars["externalURL"] = p.ExternalURL
	vars["receiver"] = p.Receiver
	vars["groupKey"] = p.GroupKey
	vars["commonLabels"] = formatKV(p.CommonLabels)
	vars["alertDetails"] = details.String()
	vars["source"] = "prometheus"
	if p.Message != "" {
		vars["message"] = p.Message
	}
	if p.State != "" {
		vars["state"] = p.State
		vars["source"] = "grafana"
	}

	fp := p.GroupKey
	if first != nil && first.Fingerprint != "" {
		fp = first.Fingerprint
	} else if alertname != "" {
		sum := sha256.Sum256([]byte(alertname + "|" + first.Labels["instance"]))
		fp = hex.EncodeToString(sum[:])
	}
	if fp == "" {
		// Grafana 旧式 / 空 alerts 载荷没有 groupKey/fingerprint：按状态+标题+
		// 正文+公共标签兜底哈希，避免所有这类事件共享空指纹（去重/工单全串号）。
		sum := sha256.Sum256([]byte("prometheus:" + string(status) + "|" + title + "|" +
			p.Message + "|" + formatKV(p.CommonLabels)))
		fp = hex.EncodeToString(sum[:])
	}

	return domain.Event{
		Source: "prometheus", Status: status, Severity: severity, Title: title,
		Fingerprint: fp, Labels: labels, Vars: vars,
		DefaultTemplate: DefaultPrometheusTemplate,
	}, nil
}

// getAnnotation/getGenerator 允许 first 为 nil 时的安全取值。
func (a *amAlert) getAnnotation(key string) string {
	if a == nil {
		return ""
	}
	return a.Annotations[key]
}
func (a *amAlert) getGenerator() string {
	if a == nil {
		return ""
	}
	return a.GeneratorURL
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}
