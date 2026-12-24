package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func firingEvent() Event {
	return Event{
		Source: "prometheus", Status: StatusFiring, Severity: "critical",
		Title: "HighCPU", Fingerprint: "fp-default",
		Labels: map[string]string{"alertname": "HighCPU", "instance": "i1", "env": "prod"},
		Vars: map[string]string{
			"alertname": "HighCPU", "instance": "i1", "env": "prod",
			"severity": "critical", "status": "firing", "priority": "urgent",
		},
	}
}

func TestMatchesSeverity(t *testing.T) {
	require.True(t, MatchesSeverity(nil, "critical"))
	require.True(t, MatchesSeverity([]string{"critical"}, "critical"))
	require.True(t, MatchesSeverity([]string{"Critical"}, "critical"))
	require.False(t, MatchesSeverity([]string{"warning"}, "critical"))
}

func TestFirstMatchingRule(t *testing.T) {
	ev := firingEvent()
	rules := []Rule{
		{Match: RuleMatch{Severity: []string{"warning"}}},
		{Match: RuleMatch{Severity: []string{"critical"}, Labels: map[string]string{"env": "prod"}}},
		{Match: RuleMatch{Severity: []string{"critical"}}},
	}
	hit := FirstMatchingRule(rules, ev, ev.Vars)
	require.NotNil(t, hit)
	require.Equal(t, "prod", ev.Vars["env"])

	// labels 子集不匹配 → 跳到下一条
	ev2 := firingEvent()
	ev2.Vars["env"] = "staging"
	hit2 := FirstMatchingRule(rules, ev2, ev2.Vars)
	require.NotNil(t, hit2)
	// labels 子集不匹配 → 落到第三条（仅 severity 白名单）
	require.Same(t, &rules[2], hit2)

	// 全不命中
	ev3 := firingEvent()
	ev3.Severity = "info"
	ev3.Vars["severity"] = "info"
	require.Nil(t, FirstMatchingRule(rules, ev3, ev3.Vars))
}

func TestRuleMatchExprAndStatus(t *testing.T) {
	ev := firingEvent()
	rule := Rule{Match: RuleMatch{Status: "firing", Expr: `env == "prod" && severity == "critical"`}}
	require.NotNil(t, FirstMatchingRule([]Rule{rule}, ev, ev.Vars))

	bad := Rule{Match: RuleMatch{Status: "resolved"}}
	require.Nil(t, FirstMatchingRule([]Rule{bad}, ev, ev.Vars))
}

func TestIsSilenced(t *testing.T) {
	now := time.Now().UTC()
	future := now.Add(time.Hour).Format(time.RFC3339)
	past := now.Add(-time.Hour).Format(time.RFC3339)

	permanent := Rule{Silence: []RuleSilence{{Match: map[string]string{"alertname": "HighCPU"}}}}
	require.True(t, IsSilenced(&permanent, firingEvent().Vars, now))

	expired := Rule{Silence: []RuleSilence{{Match: map[string]string{"alertname": "HighCPU"}, Until: past}}}
	require.False(t, IsSilenced(&expired, firingEvent().Vars, now))

	active := Rule{Silence: []RuleSilence{{Match: map[string]string{"alertname": "HighCPU"}, Until: future}}}
	require.True(t, IsSilenced(&active, firingEvent().Vars, now))

	exprRule := Rule{Silence: []RuleSilence{{Expr: `env == "prod"`}}}
	require.True(t, IsSilenced(&exprRule, firingEvent().Vars, now))

	noHit := Rule{Silence: []RuleSilence{{Match: map[string]string{"alertname": "Other"}}}}
	require.False(t, IsSilenced(&noHit, firingEvent().Vars, now))

	// 表达式编译失败不得静默（fail-open，避免坏配置永久吞告警）
	broken := Rule{Silence: []RuleSilence{{Expr: `env ==`}}}
	require.False(t, IsSilenced(&broken, firingEvent().Vars, now))
}

func TestApplyEnrich(t *testing.T) {
	vars := map[string]string{"env": "cn-north"}
	rule := Rule{Enrich: map[string]map[string]string{
		"env": {"cn-north": "北京机房", "cn-south": "广州机房"},
	}}
	ApplyEnrich(&rule, vars)
	require.Equal(t, "北京机房", vars["env"])

	vars2 := map[string]string{"env": "unknown"}
	ApplyEnrich(&rule, vars2)
	require.Equal(t, "unknown", vars2["env"])

	// 链式映射必须按原值快照求值（不受 map 遍历顺序影响）
	chain := Rule{Enrich: map[string]map[string]string{
		"env": {"a": "b"},
		"b":   {"b": "c"},
	}}
	for i := 0; i < 20; i++ {
		v := map[string]string{"env": "a", "b": "b"}
		ApplyEnrich(&chain, v)
		require.Equal(t, "b", v["env"])
		require.Equal(t, "c", v["b"])
	}
}

func TestDedupFingerprintStable(t *testing.T) {
	vars := map[string]string{"alertname": "HighCPU", "instance": "i1"}
	a := DedupFingerprint([]string{"alertname", "instance"}, vars, "fallback")
	b := DedupFingerprint([]string{"instance", "alertname"}, vars, "fallback")
	require.Equal(t, a, b)
	require.Equal(t, "fallback", DedupFingerprint(nil, vars, "fallback"))

	vars2 := map[string]string{"alertname": "HighCPU", "instance": "i2"}
	require.NotEqual(t, a, DedupFingerprint([]string{"alertname", "instance"}, vars2, "fallback"))
}

func TestActionApplicable(t *testing.T) {
	vars := map[string]string{"severity": "critical"}
	require.True(t, ActionApplicable(&RuleAction{}, vars))
	require.True(t, ActionApplicable(&RuleAction{If: `severity == "critical"`}, vars))
	require.False(t, ActionApplicable(&RuleAction{If: `severity == "warning"`}, vars))
	require.False(t, ActionApplicable(&RuleAction{If: `missing_var == "x"`}, vars))
}

func TestEvalBool(t *testing.T) {
	vars := map[string]string{"env": "prod", "n": "3"}
	ok, err := EvalBool(`env == "prod" && n > "2"`, vars)
	require.NoError(t, err)
	require.True(t, ok)

	_, err = EvalBool(`env ==`, vars)
	require.Error(t, err)

	ok, err = EvalBool(`missing == "x"`, vars)
	require.NoError(t, err)
	require.False(t, ok)

	ok, err = EvalBool("", vars)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestValidateConfig(t *testing.T) {
	good := Config{Rules: []Rule{{
		Match:    RuleMatch{Expr: `env == "prod"`},
		Silence:  []RuleSilence{{Until: time.Now().UTC().Add(time.Hour).Format(time.RFC3339)}},
		Dedup:    &RuleDedup{GroupBy: []string{"alertname"}, WindowSeconds: 300},
		Actions:  []RuleAction{{If: `severity == "critical"`, Channels: []string{"01J"}}},
		Escalate: &RuleEscalate{AfterMinutes: 30, Channels: []string{"01J"}, MaxRepeats: 3},
	}}}
	require.NoError(t, ValidateConfig(good))

	badExpr := Config{Rules: []Rule{{Match: RuleMatch{Expr: `env ==`}}}}
	err := ValidateConfig(badExpr)
	require.Error(t, err)
	require.Contains(t, err.Error(), "match.expr")

	badUntil := Config{Rules: []Rule{{Silence: []RuleSilence{{Until: "not-a-time"}}}}}
	require.Error(t, ValidateConfig(badUntil))

	noEscalateChannels := Config{Rules: []Rule{{Escalate: &RuleEscalate{AfterMinutes: 1}}}}
	require.Error(t, ValidateConfig(noEscalateChannels))

	negWindow := Config{Rules: []Rule{{Dedup: &RuleDedup{WindowSeconds: -1}}}}
	require.Error(t, ValidateConfig(negWindow))
}
