package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/expr-lang/expr"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
)

const (
	maxRules          = 100
	maxRuleActions    = 50
	maxRuleSilences   = 50
	maxDedupGroupKeys = 32
	maxEnrichKeys     = 100
	maxEscalateMin    = 30 * 24 * 60
	maxEscalateRepeat = 100
)

// ValidateConfig 保存期校验：expr 可编译、until RFC3339、结构完整性。
// 目标通道/模板的归属校验由 app 层做（需要 repo）。
func ValidateConfig(cfg Config) error {
	if len(cfg.Rules) > maxRules {
		return kerrors.New(kerrors.CodeInvalidArgument, fmt.Sprintf("too many rules (max %d)", maxRules))
	}
	if len(cfg.Targets) > 200 {
		return kerrors.New(kerrors.CodeInvalidArgument, "too many target channels")
	}
	for _, ch := range cfg.Targets {
		if strings.TrimSpace(ch) == "" {
			return kerrors.New(kerrors.CodeInvalidArgument, "targets has empty channel id")
		}
	}
	seenRule := map[string]bool{}
	for i := range cfg.Rules {
		if name := strings.TrimSpace(cfg.Rules[i].Name); name != "" {
			if seenRule[name] {
				return kerrors.New(kerrors.CodeInvalidArgument, fmt.Sprintf("duplicate rule name %q", name))
			}
			seenRule[name] = true
		}
		if err := validateRule(&cfg.Rules[i]); err != nil {
			name := cfg.Rules[i].Name
			if name == "" {
				name = fmt.Sprintf("#%d", i)
			}
			return kerrors.Wrap(kerrors.CodeInvalidArgument, fmt.Sprintf("rule %s: %s", name, err.Error()), err)
		}
	}
	return nil
}

func validateRule(r *Rule) error {
	if utf8.RuneCountInString(strings.TrimSpace(r.Name)) > 128 {
		return fmt.Errorf("name too long (max 128)")
	}
	if len(r.Silence) > maxRuleSilences {
		return fmt.Errorf("too many silence entries (max %d)", maxRuleSilences)
	}
	if len(r.Enrich) > maxEnrichKeys {
		return fmt.Errorf("too many enrich keys (max %d)", maxEnrichKeys)
	}
	if err := compileCheck(r.Match.Expr); err != nil {
		return fmt.Errorf("match.expr: %s", err.Error())
	}
	for _, s := range r.Silence {
		if err := compileCheck(s.Expr); err != nil {
			return fmt.Errorf("silence.expr: %s", err.Error())
		}
		if s.Until != "" {
			if _, err := time.Parse(time.RFC3339, s.Until); err != nil {
				return fmt.Errorf("silence.until: %s", err.Error())
			}
		}
	}
	if r.Dedup != nil {
		if len(r.Dedup.GroupBy) > maxDedupGroupKeys {
			return fmt.Errorf("dedup.group_by too long (max %d)", maxDedupGroupKeys)
		}
		for _, g := range r.Dedup.GroupBy {
			if strings.TrimSpace(g) == "" {
				return fmt.Errorf("dedup.group_by has empty key")
			}
		}
		if r.Dedup.WindowSeconds < 0 || r.Dedup.WindowSeconds > 30*24*3600 {
			return fmt.Errorf("dedup.window_seconds out of range")
		}
	}
	if len(r.Actions) > maxRuleActions {
		return fmt.Errorf("too many actions (max %d)", maxRuleActions)
	}
	for i := range r.Actions {
		if err := compileCheck(r.Actions[i].If); err != nil {
			return fmt.Errorf("actions[%d].if: %s", i, err.Error())
		}
	}
	if r.Escalate != nil {
		if len(r.Escalate.Channels) == 0 {
			return fmt.Errorf("escalate.channels is required")
		}
		if r.Escalate.AfterMinutes < 0 || r.Escalate.AfterMinutes > maxEscalateMin {
			return fmt.Errorf("escalate.after_minutes out of range")
		}
		if r.Escalate.MaxRepeats < 0 || r.Escalate.MaxRepeats > maxEscalateRepeat {
			return fmt.Errorf("escalate.max_repeats out of range")
		}
	}
	return nil
}

func compileCheck(src string) error {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	_, err := expr.Compile(src, expr.AsBool(), expr.AllowUndefinedVariables())
	if err != nil {
		return err
	}
	return nil
}
