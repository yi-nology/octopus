package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEvalBoolHostileExpressionsBounded(t *testing.T) {
	vars := map[string]string{"severity": "critical"}
	start := time.Now()
	// 大 range + map：MemoryBudget（1e6）应尽快中止 → 运行期错误 → false，不 panic 不挂死
	ok, err := EvalBool(`len(map(1..100000000, {#})) > 0`, vars)
	require.NoError(t, err)
	require.False(t, ok)
	require.Less(t, time.Since(start), 5*time.Second, "hostile expression must abort quickly via memory budget")

	// 语法错误 → 编译期 error（保存期 fail-fast）
	_, err = EvalBool(`severity ==`, vars)
	require.Error(t, err)
	// 缺变量/类型不符 → 运行期一律 false（不 500）
	ok, err = EvalBool(`missing == "x"`, vars)
	require.NoError(t, err)
	require.False(t, ok)
	// 正常表达式不受影响
	ok, err = EvalBool(`severity == "critical"`, vars)
	require.NoError(t, err)
	require.True(t, ok)
}
