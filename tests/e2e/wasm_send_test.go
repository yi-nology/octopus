package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	channelmysql "github.com/yi-nology/octopus/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus/internal/modules/channel/app"
	deliverymysql "github.com/yi-nology/octopus/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus/internal/modules/delivery/adapter/wasm"
	"github.com/yi-nology/octopus/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus/internal/modules/delivery/app"
	"github.com/yi-nology/octopus/internal/modules/delivery/domain"
	mediamysql "github.com/yi-nology/octopus/internal/modules/media/adapter/mysql"
	mediaapp "github.com/yi-nology/octopus/internal/modules/media/app"
	templatemysql "github.com/yi-nology/octopus/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus/internal/modules/template/app"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
	"github.com/yi-nology/octopus/migrations"
	botwasm "github.com/yi-nology/octopus/pkg/botplugin/wasm"
)

func TestWASMOneBotSendFlow(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/onebot", filepath.Join(dir, "onebot.wasm"))

	var path string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"status":"ok","retcode":0}`))
	}))
	defer srv.Close()

	ctx := context.Background()
	host, err := botwasm.New(ctx, dir, botwasm.Options{MaxInstances: 1, CallTimeout: 10 * time.Second})
	require.NoError(t, err)
	defer host.Close(ctx)

	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, migrations.All()))
	cipher, err := channelsecretx.NewCipher("test-key", nil)
	require.NoError(t, err)

	channelRepo := channelmysql.NewRepository(db)
	templateRepo := templatemysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	catalog := channelwasm.NewCatalog(host)
	notifier := deliverywasm.NewNotifier(host)

	channelApp := channelapp.New(channelRepo, cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp, notifier,
		id.NewULID(), clock.System{}, domain.RetryPolicy{MaxAttempts: 2, Base: time.Second, Max: time.Minute})

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "onebot", Type: "onebot",
		Config: map[string]any{
			"api_base": srv.URL, "target_type": "group", "target_id": "123", "access_token": "t",
		},
	})
	require.NoError(t, err)

	tpl, err := templateApp.CreateTemplate(ctx, templateapp.CreateTemplateCommand{
		OwnerID: "u1", Name: "wasm", Content: "wasm says {{.msg}}", Variables: []string{"msg"},
	})
	require.NoError(t, err)

	job, err := deliveryApp.Enqueue(ctx, deliveryapp.EnqueueCommand{
		OwnerID: "u1", ChannelID: ch.ID, TemplateID: tpl.ID, Variables: map[string]any{"msg": "hello"},
	})
	require.NoError(t, err)

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 5, StaleAfter: time.Minute,
	}, clock.System{})
	require.NoError(t, w.Tick(ctx))

	require.Equal(t, "/send_group_msg", path)
	require.Equal(t, float64(123), body["group_id"])
	require.Equal(t, "wasm says hello", body["message"])

	detail, err := deliveryApp.Get(ctx, "u1", job.ID)
	require.NoError(t, err)
	require.Equal(t, string(domain.JobSucceeded), detail.Status)
	require.Len(t, detail.Attempts, 1)
	require.Equal(t, "success", detail.Attempts[0].Status)
}

// 5MiB 附件全链路：media resolver → payload base64 → wasm 出站（webhook bot）
// → 接收方收到完整 body。上限边界验证（≤5MiB 入库、~6.7MiB base64 出站）。
func TestWASMWebhookSendWithMedia(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/webhook", filepath.Join(dir, "webhook.wasm"))

	received := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 10<<20))
		received <- b
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	ctx := context.Background()
	host, err := botwasm.New(ctx, dir, botwasm.Options{MaxInstances: 1, CallTimeout: 30 * time.Second, HTTPTimeout: 30 * time.Second})
	require.NoError(t, err)
	defer host.Close(ctx)

	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, migrations.All()))
	cipher, err := channelsecretx.NewCipher("test-key", nil)
	require.NoError(t, err)

	mediaRepo := mediamysql.NewRepository(db)
	mediaApp := mediaapp.New(mediaRepo, id.NewULID(), clock.System{})
	asset, err := mediaApp.Upload(ctx, "u1", "big.png", "image/png", bytes.Repeat([]byte{0xAB}, 5<<20))
	require.NoError(t, err)
	b64, name, ctype, err := mediaApp.ResolveBase64(ctx, "u1", asset.ID)
	require.Equal(t, "big.png", name)
	require.Equal(t, "image/png", ctype)
	require.NoError(t, err)
	require.Greater(t, len(b64), 5<<20) // base64 膨胀 ~4/3（解码完整性由下方出站断言覆盖）

	channelRepo := channelmysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	catalog := channelwasm.NewCatalog(host)
	notifier := deliverywasm.NewNotifier(host)

	channelApp := channelapp.New(channelRepo, cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templatemysql.NewRepository(db), id.NewULID(), clock.System{})
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp, notifier,
		id.NewULID(), clock.System{}, domain.RetryPolicy{MaxAttempts: 2, Base: time.Second, Max: time.Minute}).
		WithMediaResolver(mediaApp) // 不挂 resolver 时 media_id 会被静默丢弃（生产 main.go 已挂）

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "big-webhook", Type: "webhook",
		Config: map[string]any{"url": srv.URL, "allow_loopback": true},
	})
	require.NoError(t, err)

	job, err := deliveryApp.QuickEnqueueMedia(ctx, "u1", ch.ID, "big attachment", asset.ID)
	require.NoError(t, err)

	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{
		Interval: time.Hour, BatchSize: 5, StaleAfter: time.Minute,
	}, clock.System{})
	go func() { _ = w.Tick(ctx) }()

	select {
	case body := <-received:
		t.Logf("BODY(%d): %s", len(body), string(body[:minInt(len(body), 400)]))
		var payload struct {
			Content string `json:"content"`
			Media   struct {
				Filename    string `json:"filename"`
				ContentType string `json:"content_type"`
				Base64      string `json:"base64"`
			} `json:"media"`
		}
		require.NoError(t, json.Unmarshal(body, &payload))
		require.Equal(t, "big attachment", payload.Content)
		require.Equal(t, "big.png", payload.Media.Filename)
		require.Equal(t, "image/png", payload.Media.ContentType)
		raw, err := base64.StdEncoding.DecodeString(payload.Media.Base64)
		require.NoError(t, err)
		require.Len(t, raw, 5<<20, "full 5MiB attachment delivered byte-exact")
		require.EqualValues(t, 0xAB, raw[0])
		require.EqualValues(t, 0xAB, raw[len(raw)-1])
		_ = job
	case <-time.After(60 * time.Second):
		t.Fatal("large attachment delivery timeout")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// 故障注入：上游异常行为下的投递语义（engine classify → 重试/终结）
func TestWASMWebhookFaultInjection(t *testing.T) {
	dir := t.TempDir()
	testkit.BuildWASM(t, "./bots/webhook", filepath.Join(dir, "webhook.wasm"))

	mode := int32(0) // 0=truncate, 1=reset, 2=429+retry-after
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		m := mode
		mu.Unlock()
		switch m {
		case 0: // 半截 JSON（合法 HTTP 200 + 截断体）
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"ok":tr`))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			panicked := recoverPanics()
			_ = panicked
		case 1: // 写一半断连
			hj, _ := w.(http.Hijacker)
			if hj != nil {
				conn, _, _ := hj.Hijack()
				if conn != nil {
					_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{partial"))
					conn.Close()
				}
			}
		case 2: // 限流 + Retry-After
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"err":"slow down"}`))
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	host, err := botwasm.New(ctx, dir, botwasm.Options{MaxInstances: 1, CallTimeout: 10 * time.Second, HTTPTimeout: 10 * time.Second})
	require.NoError(t, err)
	defer host.Close(ctx)

	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, migrations.All()))
	cipher, err := channelsecretx.NewCipher("test-key", nil)
	require.NoError(t, err)

	channelRepo := channelmysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	notifier := deliverywasm.NewNotifier(host)
	channelApp := channelapp.New(channelRepo, cipher, channelwasm.NewCatalog(host), id.NewULID(), clock.System{})
	templateApp := templateapp.New(templatemysql.NewRepository(db), id.NewULID(), clock.System{})
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp, notifier,
		id.NewULID(), clock.System{}, domain.RetryPolicy{MaxAttempts: 3, Base: 10 * time.Millisecond, Max: 50 * time.Millisecond})

	ch, err := channelApp.CreateChannel(ctx, channelapp.CreateChannelCommand{
		OwnerID: "u1", Name: "fault-webhook", Type: "webhook",
		Config: map[string]any{"url": srv.URL, "allow_loopback": true},
	})
	require.NoError(t, err)
	w := worker.New(deliveryApp, deliveryRepo, config.OutboxConfig{Interval: time.Hour}, clock.System{})

	// 场景 1：半截 200 响应 → webhook bot 不解析 body 语义（status 200 即成功）
	// —— 语义：HTTP 层成功 = 投递成功（集成方 200 响应体异常不重试）
	mu.Lock()
	mode = 0
	mu.Unlock()
	job1, err := deliveryApp.QuickEnqueue(ctx, "u1", ch.ID, "truncated-200")
	require.NoError(t, err)
	got := tickUntilTerminal(ctx, w, deliveryRepo, "u1", job1.ID)
	require.Equal(t, domain.JobSucceeded, got.Status, "200 with broken body is success (status-code contract)")

	// 场景 2：中途断连 → 网络错误 → 可重试 → 最终失败记录 retry 轨迹
	mu.Lock()
	mode = 1
	mu.Unlock()
	job2, err := deliveryApp.QuickEnqueue(ctx, "u1", ch.ID, "mid-reset")
	require.NoError(t, err)
	got2 := tickUntilTerminal(ctx, w, deliveryRepo, "u1", job2.ID)
	require.Equal(t, domain.JobFailed, got2.Status, "mid-body reset retries to exhaustion then fails")
	require.Equal(t, 3, got2.AttemptCount, "all attempts consumed")
	attempts, _ := deliveryRepo.ListByJobID(ctx, got2.ID)
	require.Len(t, attempts, 3, "each attempt leaves a trace row")

	// 场景 3：429 + Retry-After → 限流重试语义（classification 独立于普通 5xx）
	mu.Lock()
	mode = 2
	mu.Unlock()
	job3, err := deliveryApp.QuickEnqueue(ctx, "u1", ch.ID, "rate-limited")
	require.NoError(t, err)
	got3 := tickUntilTerminal(ctx, w, deliveryRepo, "u1", job3.ID)
	require.Equal(t, domain.JobFailed, got3.Status)
	require.Equal(t, "rate_limited", got3.LastErrorCode, "429 classified distinctly for backoff")
}

func recoverPanics() (r any) {
	defer func() { r = recover() }()
	return
}

// tickUntilTerminal 反复驱动 outbox tick，直至 job 进入终态（重试调度到
// next_attempt_at 的轮次需要后续 tick 认领）。
func tickUntilTerminal(ctx context.Context, w *worker.Worker, deliveryRepo *deliverymysql.Repository, owner, jobID string) *domain.Job {
	for i := 0; i < 100; i++ {
		_ = w.Tick(ctx)
		got, err := deliveryRepo.GetByPublicID(ctx, owner, jobID)
		if err == nil && (got.Status == domain.JobSucceeded || got.Status == domain.JobFailed) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := deliveryRepo.GetByPublicID(ctx, owner, jobID)
	return got
}
