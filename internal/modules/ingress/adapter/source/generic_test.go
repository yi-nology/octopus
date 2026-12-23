package source

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

func TestGenericPlainTextTitleTruncationRuneSafe(t *testing.T) {
	long := strings.Repeat("汉", 130) + "\nsecond line"
	ev, err := Generic{}.Parse([]byte(long))
	require.NoError(t, err)
	require.True(t, utf8.ValidString(ev.Title), "title must stay valid UTF-8")
	require.Equal(t, 120, utf8.RuneCountInString(ev.Title))
}

func TestGenericJSONEvent(t *testing.T) {
	ev, err := Generic{}.Parse([]byte(`{
		"title": "部署完成",
		"message": "v1.2.0 已上线",
		"status": "resolved",
		"severity": "critical",
		"labels": {"env": "prod", "severity": "warning"},
		"vars": {"version": "1.2.0"},
		"duration_ms": 1500
	}`))
	require.NoError(t, err)
	require.Equal(t, "generic", ev.Source)
	require.Equal(t, domain.StatusResolved, ev.Status)
	require.Empty(t, ev.Severity, "resolved 事件清空 severity")
	require.Equal(t, "部署完成", ev.Title)
	require.Equal(t, "prod", ev.Labels["env"])
	require.Equal(t, "1.2.0", ev.Vars["version"])
	require.Equal(t, "1500", ev.Vars["duration_ms"], "顶层标量扁平进 vars")
	require.Equal(t, "v1.2.0 已上线", ev.Vars["message"])
	require.NotEmpty(t, ev.Fingerprint)
	require.Equal(t, domain.DefaultEventTemplate, ev.DefaultTemplate)
}

func TestGenericSeverityNormalization(t *testing.T) {
	cases := map[string]string{
		"crit": "critical", "fatal": "critical", "error": "warning",
		"warn": "warning", "bogus": "info", "": "info",
	}
	for in, want := range cases {
		ev, err := Generic{}.Parse([]byte(`{"title":"t","message":"m","severity":"` + in + `"}`))
		require.NoError(t, err)
		require.Equal(t, want, ev.Severity, in)
	}
}

func TestGenericFingerprintDeterministic(t *testing.T) {
	a, err := Generic{}.Parse([]byte(`{"title":"t","message":"m","labels":{"a":"1"}}`))
	require.NoError(t, err)
	b, err := Generic{}.Parse([]byte(`{"labels":{"a":"1"},"message":"m","title":"t"}`))
	require.NoError(t, err)
	require.Equal(t, a.Fingerprint, b.Fingerprint, "键序无关，同输入同指纹")
	c, err := Generic{}.Parse([]byte(`{"title":"t","message":"other","labels":{"a":"1"}}`))
	require.NoError(t, err)
	require.NotEqual(t, a.Fingerprint, c.Fingerprint)
}

func TestGenericPlainText(t *testing.T) {
	ev, err := Generic{}.Parse([]byte("  磁盘告警第一行\n第二行内容  "))
	require.NoError(t, err)
	require.Equal(t, "磁盘告警第一行", ev.Title)
	require.Contains(t, ev.Vars["message"], "第二行内容")
	require.Equal(t, "info", ev.Severity)
	require.NotEmpty(t, ev.Fingerprint)
}

func TestGenericRejectsEmptyAndArray(t *testing.T) {
	_, err := Generic{}.Parse([]byte("   "))
	require.Error(t, err)
	_, err = Generic{}.Parse([]byte(`[1,2]`))
	require.Error(t, err)
	_, err = Generic{}.Parse([]byte(`{bad json`))
	require.Error(t, err)
}
