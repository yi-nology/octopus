package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/expr-lang/expr"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
)

// ValidateConfig 保存期校验：expr 可编译、until RFC3339、结构完整性。
// 目标通道/模板的归属校验由 app 层做（需要 repo）。
func ValidateConfig(cfg Config) error {
	for i := range cfg.Rules {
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
		for _, g := range r.Dedup.GroupBy {
			if g == "" {
				return fmt.Errorf("dedup.group_by has empty key")
			}
		}
		if r.Dedup.WindowSeconds < 0 {
			return fmt.Errorf("dedup.window_seconds < 0")
		}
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
		if r.Escalate.AfterMinutes < 0 || r.Escalate.MaxRepeats < 0 {
			return fmt.Errorf("escalate.after_minutes/max_repeats must be >= 0")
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
