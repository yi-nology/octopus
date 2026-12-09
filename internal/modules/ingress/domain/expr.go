package domain

import (
	"strings"

	"github.com/expr-lang/expr"
)

// EvalBool 对字符串模板变量求值布尔表达式；表达式语法错误返回 error
// （保存期 fail-fast），运行期求值错误/缺变量/非布尔结果一律视为 false
// （路由条件不成立，不 500）。
func EvalBool(src string, vars map[string]string) (bool, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return true, nil
	}
	program, err := expr.Compile(src, expr.AsBool(), expr.Env(vars), expr.AllowUndefinedVariables())
	if err != nil {
		return false, err
	}
	out, err := expr.Run(program, vars)
	if err != nil {
		// 运行期求值错误（缺变量/类型不符）→ 条件不成立
		return false, nil
	}
	b, ok := out.(bool)
	if !ok {
		return false, nil
	}
	return b, nil
}
