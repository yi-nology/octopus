package source

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

func TestRegistry(t *testing.T) {
	r := NewRegistry(Prometheus{}, Zeus{}, Agent{})
	require.Len(t, r.Sources(), 3)
	_, ok := r.Get("prometheus")
	require.True(t, ok)
	_, ok = r.Get("nope")
	require.False(t, ok)
}

func TestPrometheusParse(t *testing.T) {
	raw := []byte(`{
		"version": "4", "groupKey": "gk-1", "status": "firing",
		"receiver": "octopus", "externalURL": "http://am.example.com",
		"commonLabels": {"env": "prod"},
		"commonAnnotations": {"runbook": "https://runbook/x"},
		"alerts": [{
			"status": "firing",
			"labels": {"alertname": "HighCPU", "instance": "i1", "severity": "critical"},
			"annotations": {"summary": "CPU over 90%", "description": "on i1"},
			"fingerprint": "fp-123", "generatorURL": "http://prom/x"
		}, {
			"status": "firing",
			"labels": {"alertname": "HighMem", "instance": "i2", "severity": "warning"},
			"annotations": {"summary": "Mem high"}
		}]
	}`)
	ev, err := Prometheus{}.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "prometheus", ev.Source)
	require.Equal(t, domain.StatusFiring, ev.Status)
	require.Equal(t, "critical", ev.Severity)
	require.Equal(t, "fp-123", ev.Fingerprint)
	require.Equal(t, "prod", ev.Vars["env"])
	require.Equal(t, "HighCPU", ev.Vars["alertname"])
	require.Equal(t, "2", ev.Vars["alertCount"])
	require.Equal(t, "2", ev.Vars["firingCount"])
	require.Equal(t, "0", ev.Vars["resolvedCount"])
	require.Equal(t, "CPU over 90%", ev.Vars["summary"])
	require.Equal(t, "https://runbook/x", ev.Vars["runbook"])
	require.Contains(t, ev.Vars["alertDetails"], "HighMem")
	require.NotEmpty(t, ev.DefaultTemplate)
}

func TestPrometheusResolvedAndFpFallback(t *testing.T) {
	raw := []byte(`{"status":"resolved","alerts":[{"status":"resolved",
		"labels":{"alertname":"HighCPU","instance":"i1"}}]}`)
	ev, err := Prometheus{}.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, domain.StatusResolved, ev.Status)
	require.NotEmpty(t, ev.Fingerprint)
	require.NotEqual(t, "gk", ev.Fingerprint)
}

// Grafana 旧式载荷没有 groupKey/alerts/fingerprint：必须生成非空且区分内容的兜底指纹。
func TestPrometheusGrafanaFallbackFingerprint(t *testing.T) {
	a, err := Prometheus{}.Parse([]byte(`{"title":"CPU high","message":"cpu 95%","state":"alerting"}`))
	require.NoError(t, err)
	require.NotEmpty(t, a.Fingerprint)
	require.Equal(t, "grafana", a.Vars["source"])

	b, err := Prometheus{}.Parse([]byte(`{"title":"CPU high","message":"memory 95%","state":"alerting"}`))
	require.NoError(t, err)
	require.NotEmpty(t, b.Fingerprint)
	require.NotEqual(t, a.Fingerprint, b.Fingerprint, "different payloads must not share empty fingerprint")

	a2, err := Prometheus{}.Parse([]byte(`{"title":"CPU high","message":"cpu 95%","state":"alerting"}`))
	require.NoError(t, err)
	require.Equal(t, a.Fingerprint, a2.Fingerprint)
}

func TestZeusParse(t *testing.T) {
	raw := []byte(`{"source":"zeus-task","event":"task_failed",
		"task":{"name":"nightly-sync","id":42,"cron":"0 2 * * *","url":"http://z/t/42"},
		"run":{"id":"r-9","error":"boom","http_status":502,"duration_ms":1234,"consecutive_failures":2}}`)
	ev, err := Zeus{}.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "zeus", ev.Source)
	require.Equal(t, domain.StatusFiring, ev.Status)
	require.Equal(t, "error", ev.Severity)
	require.Equal(t, "nightly-sync", ev.Vars["taskName"])
	require.Equal(t, "42", ev.Vars["taskId"])
	require.Equal(t, "502", ev.Vars["httpStatus"])
	require.Equal(t, "1234", ev.Vars["durationMs"])
	require.Equal(t, "2", ev.Vars["consecutiveFailures"])

	ev2, err := Zeus{}.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, ev.Fingerprint, ev2.Fingerprint)
}

func TestAgentParse(t *testing.T) {
	raw := []byte(`{"source":"agent","agent":"zcode","event":"permission_request",
		"session_id":"s-1","title":"needs approval","message":"rm -rf /tmp/x",
		"project":"octopus","branch":"main","model":"glm","priority":"urgent",
		"extra":{"customKey":"v"}}`)
	ev, err := Agent{}.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "agent", ev.Source)
	require.Equal(t, domain.StatusFiring, ev.Status)
	require.Equal(t, "critical", ev.Severity)
	require.Equal(t, "s-1", ev.Vars["sessionId"])
	require.Equal(t, "v", ev.Vars["customKey"])
	require.Equal(t, "zcode", ev.Vars["agent"])

	raw2 := []byte(`{"source":"agent","agent":"zcode","event":"session_end","session_id":"s-1"}`)
	ev2, err := Agent{}.Parse(raw2)
	require.NoError(t, err)
	require.Equal(t, domain.StatusResolved, ev2.Status)

	ev3, _ := Agent{}.Parse(raw)
	ev4, _ := Agent{}.Parse(raw)
	require.Equal(t, ev3.Fingerprint, ev4.Fingerprint)
}

func TestAgentBadPayload(t *testing.T) {
	_, err := Agent{}.Parse([]byte(`not-json`))
	require.Error(t, err)
	_, err = Prometheus{}.Parse([]byte(`not-json`))
	require.Error(t, err)
	_, err = Zeus{}.Parse([]byte(`not-json`))
	require.Error(t, err)
}
