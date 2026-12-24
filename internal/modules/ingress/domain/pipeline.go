package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// MatchesSeverity 隐式规则 severity 白名单：空 = 放行。
func MatchesSeverity(filter []string, severity string) bool {
	if len(filter) == 0 {
		return true
	}
	for _, s := range filter {
		if strings.EqualFold(s, severity) {
			return true
		}
	}
	return false
}

// FirstMatchingRule 返回首条命中规则；未命中返回 nil（调用方回退隐式默认规则）。
func FirstMatchingRule(rules []Rule, ev Event, vars map[string]string) *Rule {
	for i := range rules {
		if ruleMatches(&rules[i], ev, vars) {
			return &rules[i]
		}
	}
	return nil
}

func ruleMatches(r *Rule, ev Event, vars map[string]string) bool {
	m := r.Match
	if m.Source != "" && m.Source != ev.Source {
		return false
	}
	if len(m.Severity) > 0 && !containsFold(m.Severity, ev.Severity) {
		return false
	}
	if m.Status != "" && !strings.EqualFold(m.Status, string(ev.Status)) {
		return false
	}
	if m.Agent != "" && m.Agent != vars["agent"] {
		return false
	}
	if m.Event != "" && m.Event != vars["event"] {
		return false
	}
	if m.Priority != "" && m.Priority != vars["priority"] {
		return false
	}
	if len(m.Labels) > 0 {
		for k, want := range m.Labels {
			if vars[k] != want {
				return false
			}
		}
	}
	if m.Expr != "" {
		ok, err := EvalBool(m.Expr, vars)
		if err != nil || !ok {
			return false
		}
	}
	return true
}

func containsFold(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

// IsSilenced 静默判定：match（vars 子集精确匹配）或 expr 任一命中即静默；
// until（RFC3339）为空表示永久静默，过期后该条不再参与。
func IsSilenced(rule *Rule, vars map[string]string, now time.Time) bool {
	for i := range rule.Silence {
		s := &rule.Silence[i]
		if s.Until != "" {
			until, err := time.Parse(time.RFC3339, s.Until)
			if err != nil || !now.Before(until) {
				// 解析失败或已过期 → 该静默条目失效
				continue
			}
		}
		hit := len(s.Match) == 0 && s.Expr == ""
		if !hit && len(s.Match) > 0 {
			hit = true
			for k, want := range s.Match {
				if vars[k] != want {
					hit = false
					break
				}
			}
		}
		if !hit && s.Expr != "" {
			// 表达式错误按「不命中」处理（fail-open 投递）：静默条件写坏/编译失败
			// 不能把告警永久静音。
			if ok, err := EvalBool(s.Expr, vars); err == nil && ok {
				hit = true
			}
		}
		if hit {
			return true
		}
	}
	return false
}

// ApplyEnrich 变量增强：命中映射时覆盖 vars[k]。
// 先快照原值再写入，避免链式映射（a→b、b→c）因 map 遍历顺序随机而结果不稳定。
func ApplyEnrich(rule *Rule, vars map[string]string) {
	if len(rule.Enrich) == 0 {
		return
	}
	orig := make(map[string]string, len(rule.Enrich))
	for k := range rule.Enrich {
		orig[k] = vars[k]
	}
	for k, mapping := range rule.Enrich {
		if mapped, ok := mapping[orig[k]]; ok {
			vars[k] = mapped
		}
	}
}

// DedupFingerprint 去重指纹：group_by 变量按名排序后 sha256；
// 无 group_by 时用 Event 默认指纹。缺变量按空串参与（保证指纹稳定）。
func DedupFingerprint(groupBy []string, vars map[string]string, fallback string) string {
	if len(groupBy) == 0 {
		return fallback
	}
	keys := append([]string(nil), groupBy...)
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(vars[k])
		b.WriteByte('|')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// ActionApplicable 动作级条件（if 表达式）；表达式错误视为不适用。
func ActionApplicable(action *RuleAction, vars map[string]string) bool {
	if action.If == "" {
		return true
	}
	ok, err := EvalBool(action.If, vars)
	return err == nil && ok
}
