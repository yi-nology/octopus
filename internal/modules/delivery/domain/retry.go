package domain

import (
	"time"

	"github.com/oekit/concurrency/retry"
)

// retryJitterRatio 计算退避的单边比例抖动（最终延迟 ∈ [计算值, 计算值*1.2)）。
// 无抖动时上游故障会让一批同时失败的任务钉在同一秒重试（雷群效应）；
// 比例抖动在高尝试档仍保持恒定占比（固定抖动量在 5m 档只占千分之几，形同虚设）。
const retryJitterRatio = 0.2

type RetryPolicy struct {
	MaxAttempts int
	Base        time.Duration
	Max         time.Duration
}

// Delay 返回第 attempt 次失败后的实际重试间隔。
// 退避公式、抖动、封顶收敛到 oekit concurrency/retry 单源（不再手抄指数公式）；
// 服务端建议值（Retry-After）覆盖计算退避且不叠加抖动——建议是对本次限流窗口的
// 直接指令，抖动会打乱服务端调度（与上游 DelayHint 契约同口径）。
func (p RetryPolicy) Delay(attempt int, retryAfter time.Duration) time.Duration {
	base, maxDelay := p.Base, p.Max
	if base <= 0 {
		base = time.Second
	}
	if maxDelay <= 0 {
		maxDelay = 5 * time.Minute
	}
	if retryAfter > 0 {
		if retryAfter > maxDelay {
			return maxDelay
		}
		return retryAfter
	}
	d := retry.Delay(retry.Config{
		Attempts:    1, // 公式面不使用；Do/DoValue 才消费
		Delay:       base,
		MaxDelay:    maxDelay,
		Exponential: true,
		JitterRatio: retryJitterRatio,
	}, attempt, nil)
	// 上游抖动发生在封顶之后（可为 MaxDelay 的 1+ratio 倍），这里把 Max
	// 收回成硬上限：深档封顶后恒等于 MaxDelay，语义与原实现一致。
	if d > maxDelay {
		return maxDelay
	}
	return d
}
