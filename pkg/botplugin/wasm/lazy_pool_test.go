package wasm

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestLazyInstancesCreatedOnDemand：启动只创建读 manifest 的那一个实例，
// 其余在 acquire 时按需创建；名额用尽且无空闲实例时按 AcquireTimeout 超时。
func TestLazyInstancesCreatedOnDemand(t *testing.T) {
	dir := buildEcho(t)
	h, err := New(context.Background(), dir, Options{
		MaxInstances: 3, CallTimeout: 5 * time.Second, AcquireTimeout: 300 * time.Millisecond,
	})
	require.NoError(t, err)
	defer h.Close(context.Background())

	p := h.plugins["echobot"]
	require.Len(t, p.pool, 1, "启动期只应创建读 manifest 的实例")
	require.Len(t, p.slots, 1, "已创建实例各占一席")

	insts := make([]*instance, 0, 3)
	for i := 0; i < 3; i++ {
		inst, err := h.acquire(context.Background(), p)
		require.NoError(t, err)
		insts = append(insts, inst)
	}
	require.Len(t, p.slots, 3, "三个实例各占一席")

	_, err = h.acquire(context.Background(), p)
	require.ErrorIs(t, err, context.DeadlineExceeded, "名额用尽且无空闲应超时")

	// 归还后复用同一实例，不再新建
	h.release(context.Background(), p, insts[0], false)
	again, err := h.acquire(context.Background(), p)
	require.NoError(t, err)
	require.Same(t, insts[0], again)
	require.Len(t, p.slots, 3)
}

// TestBadInstanceReleasedLazily：坏实例关闭并归还名额，下次 acquire 懒重建新实例。
func TestBadInstanceReleasedLazily(t *testing.T) {
	dir := buildEcho(t)
	h, err := New(context.Background(), dir, Options{MaxInstances: 2, CallTimeout: 5 * time.Second})
	require.NoError(t, err)
	defer h.Close(context.Background())

	p := h.plugins["echobot"]
	inst, err := h.acquire(context.Background(), p)
	require.NoError(t, err)
	oldName := inst.name
	h.release(context.Background(), p, inst, true)
	require.Len(t, p.pool, 0, "坏实例关闭后不回池")
	require.Len(t, p.slots, 0, "坏实例归还名额")

	repl, err := h.acquire(context.Background(), p)
	require.NoError(t, err)
	require.NotEqual(t, oldName, repl.name, "懒重建应使用新实例名")
	require.Len(t, p.slots, 1)
}

// TestConcurrentAcquireRespectsMaxInstances：并发借还下在册实例数不超过名额，
// 超出的 acquire 在预算内失败，归还后仍可正常取用。
func TestConcurrentAcquireRespectsMaxInstances(t *testing.T) {
	dir := buildEcho(t)
	h, err := New(context.Background(), dir, Options{
		MaxInstances: 2, CallTimeout: 5 * time.Second, AcquireTimeout: 100 * time.Millisecond,
	})
	require.NoError(t, err)
	defer h.Close(context.Background())

	p := h.plugins["echobot"]
	var wg sync.WaitGroup
	var mu sync.Mutex
	got, failed := 0, 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inst, err := h.acquire(context.Background(), p)
			if err != nil {
				mu.Lock()
				failed++
				mu.Unlock()
				return
			}
			mu.Lock()
			got++
			mu.Unlock()
			time.Sleep(400 * time.Millisecond) // 占住实例超过等待预算，制造名额竞争
			h.release(context.Background(), p, inst, false)
		}()
	}
	wg.Wait()
	require.Greater(t, got, 0)
	require.Greater(t, failed, 0, "名额不足时应有 acquire 按预算失败")
	require.LessOrEqual(t, len(p.slots), 2)

	inst, err := h.acquire(context.Background(), p)
	require.NoError(t, err)
	h.release(context.Background(), p, inst, false)
}
