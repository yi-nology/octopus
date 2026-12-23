// Package keyedlimiter 按键令牌桶注册表：octopus 侧薄适配，
// 桶实现 / 容量护栏 / 空闲回收 / 速率热更 / Retry-After 全部由
// github.com/oekit/concurrency/ratelimit 的 KeyedLimiterOf 承载。
package keyedlimiter

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/oekit/concurrency/ratelimit"
	"golang.org/x/time/rate"
)

type Option func(*registryConfig)

type registryConfig struct {
	maxEntries     int
	fullRetryAfter int
	idleTTL        time.Duration
}

// WithMaxEntries 桶表条目上限（随机 key 洪水下的内存护栏）。
func WithMaxEntries(max, fullRetryAfterSeconds int) Option {
	return func(c *registryConfig) {
		c.maxEntries = max
		if fullRetryAfterSeconds > 0 {
			c.fullRetryAfter = fullRetryAfterSeconds
		}
	}
}

// WithIdleTTL 条目空闲回收时间。
func WithIdleTTL(ttl time.Duration) Option {
	return func(c *registryConfig) { c.idleTTL = ttl }
}

type Registry[K comparable] struct {
	mu             sync.RWMutex
	kl             *ratelimit.KeyedLimiterOf[K]
	burst          int
	defaultPerMin  int
	maxEntries     int
	fullRetryAfter int
	idleTTL        time.Duration
}

// New 创建注册表。burst 允许的小突发条数；defaultPerMin 兜底每分钟配额。
func New[K comparable](burst, defaultPerMin int, opts ...Option) *Registry[K] {
	cfg := registryConfig{fullRetryAfter: 60}
	for _, opt := range opts {
		opt(&cfg)
	}
	r := &Registry[K]{
		burst:          burst,
		defaultPerMin:  defaultPerMin,
		maxEntries:     cfg.maxEntries,
		fullRetryAfter: cfg.fullRetryAfter,
		idleTTL:        cfg.idleTTL,
	}
	r.kl = r.newKeyed()
	return r
}

func (r *Registry[K]) newBucket(perMin int) ratelimit.Limiter {
	return ratelimit.NewTokenBucket(rate.Every(time.Minute/time.Duration(perMin)), r.burst)
}

func (r *Registry[K]) newKeyed() *ratelimit.KeyedLimiterOf[K] {
	opts := []ratelimit.KeyedOption[K]{}
	if r.maxEntries > 0 {
		opts = append(opts,
			ratelimit.WithMaxEntries[K](r.maxEntries),
			ratelimit.WithOverCapRetryAfter[K](time.Duration(r.fullRetryAfter)*time.Second),
		)
	}
	if r.idleTTL > 0 {
		opts = append(opts, ratelimit.WithIdleTTL[K](r.idleTTL))
	}
	return ratelimit.NewKeyedLimiterOf[K](
		func() ratelimit.Limiter { return r.newBucket(r.defaultPerMin) },
		opts...,
	)
}

func (r *Registry[K]) normRate(perMin int) int {
	if perMin <= 0 {
		return r.defaultPerMin
	}
	return perMin
}

// AllowWithRetryAfter 获取配额；拒绝时返回建议 Retry-After 秒数（至少 1）。
func (r *Registry[K]) AllowWithRetryAfter(key K, perMin int) (int, bool) {
	perMin = r.normRate(perMin)
	// 与 Reset 互斥：Reset 重建 kl 并 Close 旧实例，并发 Allow 不能读到已关闭/半替换的 kl。
	r.mu.RLock()
	kl := r.kl
	wait, ok, overCap := kl.AllowWithRateWithRetryAfter(key, int64(perMin),
		func() ratelimit.Limiter { return r.newBucket(perMin) })
	r.mu.RUnlock()
	if ok {
		return 0, true
	}
	if overCap {
		return r.fullRetryAfter, false
	}
	return int(math.Max(1, math.Ceil(wait.Seconds()))), false
}

// Reset 清空全部桶（测试/运维复位）：整表重建。
func (r *Registry[K]) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.kl
	r.kl = r.newKeyed()
	_ = old.Close(context.Background())
}

// Len 当前登记条目数（观测用）。
func (r *Registry[K]) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.kl.Len()
}
