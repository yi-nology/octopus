package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	callbackmysql "github.com/yi-nology/octopus/internal/modules/callback/adapter/mysql"
	"github.com/yi-nology/octopus/internal/modules/callback/domain"
	"github.com/yi-nology/octopus/internal/modules/channel/adapter/secretx"
	channelport "github.com/yi-nology/octopus/internal/modules/channel/port"
	deliverydomain "github.com/yi-nology/octopus/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

type fakeChannels struct{ snap *channelport.Snapshot }

func (f *fakeChannels) GetSnapshot(context.Context, string, string) (*channelport.Snapshot, error) {
	return f.snap, nil
}
func (f *fakeChannels) GetSnapshotByID(context.Context, uint64) (*channelport.Snapshot, error) {
	return f.snap, nil
}

func newApp(t *testing.T) *App {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, callbackmysql.Migrations()))
	cipher, err := secretx.NewCipher("callback-test-key", nil)
	require.NoError(t, err)
	ch := &fakeChannels{snap: &channelport.Snapshot{PublicID: "01CH", Type: "telegram"}}
	return New(callbackmysql.NewRepository(db), cipher, ch, id.NewULID(), clock.System{})
}

// create 建一条指向 placeholder 的订阅；返回仓储对象与明文密钥。
func create(t *testing.T, a *App) (*domain.Webhook, string) {
	t.Helper()
	dto, raw, err := a.Create(context.Background(), CreateCommand{
		OwnerID: "u1", URL: "http://127.0.0.1:1/x", OnSuccess: true, OnFailure: true,
	})
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	w, err := a.repo.GetByPublicID(context.Background(), "u1", dto.ID)
	require.NoError(t, err)
	return w, raw
}

// repoint 改指向测试接收端（Update 而非重复 Create，避免唯一键冲突）。
func repoint(t *testing.T, a *App, w *domain.Webhook, url string) {
	t.Helper()
	require.NoError(t, a.repo.Update(context.Background(), &domain.Webhook{
		ID: w.ID, PublicID: w.PublicID, OwnerID: w.OwnerID, URL: url,
		Secret: w.Secret, SecretCipher: w.SecretCipher, SecretKeyVersion: w.SecretKeyVersion,
		OnSuccess: true, OnFailure: true, AllowLoopback: true, Enabled: true,
		CreatedAt: w.CreatedAt, UpdatedAt: time.Now().UTC(),
	}))
}

func TestCRUDAndSecretLifecycle(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()

	dto, raw, err := a.Create(ctx, CreateCommand{OwnerID: "u1", URL: "https://ci.example.com/hook", OnSuccess: true})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(raw, "whsec_"))
	require.True(t, dto.HasSecret)
	list, err := a.List(ctx, "u1", false, pagination.New(1, 20))
	require.NoError(t, err)
	require.Equal(t, int64(1), list.Pagination.Total)

	_, _, err = a.Create(ctx, CreateCommand{OwnerID: "u1", URL: "https://x.com/h"})
	require.Error(t, err, "至少要开一个事件")
	_, _, err = a.Create(ctx, CreateCommand{OwnerID: "u1", URL: "ftp://x", OnSuccess: true})
	require.Error(t, err, "只允许 http(s)")

	rotated := "whsec_rotated"
	hook2, yes := "https://ci.example.com/hook2", true
	d2, err := a.Update(ctx, UpdateCommand{
		OwnerID: "u1", PublicID: dto.ID, URL: &hook2,
		OnSuccess: &yes, OnFailure: &yes, Enabled: &yes, Secret: rotated,
	})
	require.NoError(t, err)
	require.Equal(t, "https://ci.example.com/hook2", d2.URL)
	w, err := a.repo.GetByPublicID(ctx, "u1", dto.ID)
	require.NoError(t, err)
	got, err := a.decryptSecret(w)
	require.NoError(t, err)
	require.Equal(t, rotated, got)

	require.NoError(t, a.Delete(ctx, "u1", dto.ID))
	_, err = a.repo.GetByPublicID(ctx, "u1", dto.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
}

// PATCH 语义：未传字段保持原值，显式 false 才覆盖（避免局部更新把开关静默关掉）。
func TestUpdatePartialPreservesOmittedFields(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	dto, _, err := a.Create(ctx, CreateCommand{
		OwnerID: "u1", URL: "https://ci.example.com/hook",
		OnSuccess: true, OnFailure: true, AllowLoopback: true,
	})
	require.NoError(t, err)

	url2 := "https://ci.example.com/hook2"
	d2, err := a.Update(ctx, UpdateCommand{OwnerID: "u1", PublicID: dto.ID, URL: &url2})
	require.NoError(t, err)
	require.Equal(t, url2, d2.URL)
	require.True(t, d2.OnSuccess, "omitted on_success must be preserved")
	require.True(t, d2.OnFailure, "omitted on_failure must be preserved")
	require.True(t, d2.AllowLoopback, "omitted allow_loopback must be preserved")
	require.True(t, d2.Enabled, "omitted enabled must be preserved")

	no := false
	d3, err := a.Update(ctx, UpdateCommand{OwnerID: "u1", PublicID: dto.ID, OnFailure: &no})
	require.NoError(t, err)
	require.False(t, d3.OnFailure, "explicit false must override")
	require.True(t, d3.OnSuccess, "other flags stay untouched")
}

func TestEventMatching(t *testing.T) {
	ok := &domain.Webhook{Enabled: true, OnSuccess: true, URL: "https://x"}
	fail := &domain.Webhook{Enabled: true, OnFailure: true, URL: "https://x"}
	off := &domain.Webhook{Enabled: false, OnSuccess: true, OnFailure: true, URL: "https://x"}
	none := &domain.Webhook{Enabled: true, URL: "https://x"}
	require.True(t, ok.Matches(domain.EventSendSucceeded))
	require.False(t, ok.Matches(domain.EventSendFailed))
	require.True(t, fail.Matches(domain.EventSendFailed))
	require.False(t, off.Matches(domain.EventSendSucceeded))
	require.True(t, fail.Matches(domain.EventSendTest), "test 事件命中任一开关")
	require.True(t, ok.Matches(domain.EventSendTest), "test 事件命中任一开关")
	require.False(t, none.Matches(domain.EventSendTest), "两个事件开关都关闭时不命中 test")
}

// receiver 记录请求并按脚本返回状态码（耗尽后 200）。
type receiver struct {
	mu     sync.Mutex
	script []int
	hits   []received
}

type received struct {
	event, signature, delivery string
	body                       []byte
}

func (r *receiver) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		status := 200
		if len(r.script) > 0 {
			status = r.script[0]
			r.script = r.script[1:]
		}
		r.hits = append(r.hits, received{
			event: req.Header.Get("X-Octopus-Event"), signature: req.Header.Get("X-Octopus-Signature"),
			delivery: req.Header.Get("X-Octopus-Delivery"), body: body,
		})
		r.mu.Unlock()
		w.WriteHeader(status)
	}
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.hits)
}

func (r *receiver) hit(i int) received {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hits[i]
}

func TestOnSendTerminalDispatchWithSignature(t *testing.T) {
	a := newApp(t)
	rcv := &receiver{}
	srv := httptest.NewServer(rcv.handler())
	defer srv.Close()

	w, secret := create(t, a)
	repoint(t, a, w, srv.URL)

	job := &deliverydomain.Job{
		PublicID: "01JOB", OwnerID: "u1", ChannelID: 7, Status: deliverydomain.JobSucceeded,
		AttemptCount: 1, Payload: deliverydomain.Payload{Content: "hello world"},
	}
	a.OnSendTerminal(context.Background(), job)

	require.Eventually(t, func() bool { return rcv.count() == 1 }, 5*time.Second, 20*time.Millisecond)
	got := rcv.hit(0)
	require.Equal(t, "send.succeeded", got.event)
	require.NotEmpty(t, got.delivery)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(got.body)
	require.Equal(t, "sha256="+hex.EncodeToString(mac.Sum(nil)), got.signature,
		"签名为 HMAC-SHA256(body, secret)")

	var p EventPayload
	require.NoError(t, json.Unmarshal(got.body, &p))
	require.Equal(t, "01JOB", p.Job.ID)
	require.Equal(t, "succeeded", p.Job.Status)
	require.Equal(t, "hello world", p.Job.ContentPreview)
	require.Equal(t, "01CH", p.Channel.ID)
	require.Equal(t, "telegram", p.Channel.Type)
}

func TestOnSendTerminalFilterAndRetry(t *testing.T) {
	a := newApp(t)

	// 只订阅 failed → succeeded 事件不应命中
	_, _, err := a.Create(context.Background(), CreateCommand{
		OwnerID: "u1", URL: "http://127.0.0.1:1/never", OnFailure: true,
	})
	require.NoError(t, err)
	matched, err := a.repo.ListMatching(context.Background(), "u1", domain.EventSendSucceeded)
	require.NoError(t, err)
	require.Empty(t, matched, "只订阅 failed 时 succeeded 不命中")

	// 500 → 重试到 3 次
	rcv500 := &receiver{script: []int{500, 500, 500}}
	srv500 := httptest.NewServer(rcv500.handler())
	defer srv500.Close()
	w500, _ := create(t, a)
	repoint(t, a, w500, srv500.URL)
	a.OnSendTerminal(context.Background(), &deliverydomain.Job{
		PublicID: "01J2", OwnerID: "u1", ChannelID: 7, Status: deliverydomain.JobFailed,
		LastErrorCode: "upstream_error", LastErrorMessage: "boom",
	})
	require.Eventually(t, func() bool { return rcv500.count() == 3 }, 15*time.Second, 30*time.Millisecond,
		"5xx 应重试到 3 次")

	// 400 → 只投 1 次（语义错误不重试）
	rcv400 := &receiver{script: []int{400}}
	srv400 := httptest.NewServer(rcv400.handler())
	defer srv400.Close()
	w400, _ := create(t, a)
	repoint(t, a, w400, srv400.URL)
	a.OnSendTerminal(context.Background(), &deliverydomain.Job{
		PublicID: "01J3", OwnerID: "u1", ChannelID: 7, Status: deliverydomain.JobFailed,
	})
	require.Eventually(t, func() bool { return rcv400.count() == 1 }, 5*time.Second, 20*time.Millisecond)
	time.Sleep(1500 * time.Millisecond)
	require.Equal(t, 1, rcv400.count(), "4xx 不重试")
}

func TestTestEventDispatch(t *testing.T) {
	a := newApp(t)
	rcv := &receiver{}
	srv := httptest.NewServer(rcv.handler())
	defer srv.Close()

	w, _ := create(t, a)
	repoint(t, a, w, srv.URL)

	status, err := a.Test(context.Background(), "u1", w.PublicID)
	require.NoError(t, err)
	require.Equal(t, 200, status)
	require.Equal(t, 1, rcv.count())
	require.Equal(t, "send.test", rcv.hit(0).event)
}

func TestCallbackTruncateUTF8Safe(t *testing.T) {
	s := strings.Repeat("通知🐙", 300) // 4-byte emoji + CJK
	out := truncate(s, 2048)
	require.True(t, utf8.ValidString(out), "truncate must not split a rune")
	require.True(t, strings.HasSuffix(out, "…"))
	require.LessOrEqual(t, len(out), 2048+len("…"))
}

func TestSanitizeURLStripsCredentials(t *testing.T) {
	require.Equal(t, "https://hooks.example.com/path",
		sanitizeURL("https://user:secret@hooks.example.com/path?token=abc"))
	require.Equal(t, "https://hooks.example.com/hook", sanitizeURL("https://hooks.example.com/hook"))
	require.Equal(t, "(invalid url)", sanitizeURL("http://%zz"))
}

func TestRotateSecretReturnsUsableNewSecret(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	dto, oldRaw, err := a.Create(ctx, CreateCommand{
		OwnerID: "u1", URL: "https://ci.example.com/hook", OnSuccess: true,
	})
	require.NoError(t, err)
	newRaw, err := a.RotateSecret(ctx, "u1", dto.ID)
	require.NoError(t, err)
	require.NotEqual(t, oldRaw, newRaw)
	require.True(t, strings.HasPrefix(newRaw, "whsec_"))

	w, err := a.repo.GetByPublicID(ctx, "u1", dto.ID)
	require.NoError(t, err)
	got, err := a.decryptSecret(w)
	require.NoError(t, err)
	require.Equal(t, newRaw, got)

	_, err = a.RotateSecret(ctx, "u2", dto.ID)
	require.Error(t, err, "foreign owner cannot rotate")
}

func TestValidateConfigAndSecretRejectsInjection(t *testing.T) {
	require.Error(t, domain.ValidateConfig("https://x\r\nEvil: 1", true, false))
	require.Error(t, domain.ValidateConfig("https://"+strings.Repeat("a", 2050), true, false))
	require.Error(t, domain.ValidateSecret("s\r\nX: 1"))
	require.Error(t, domain.ValidateSecret(strings.Repeat("s", 513)))
	require.NoError(t, domain.ValidateConfig("  https://ci.example.com/hook  ", true, false))
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	require.Equal(t, 5*time.Second, parseRetryAfter("5", now))
	require.Equal(t, 30*time.Second, parseRetryAfter("999", now))
	require.Equal(t, 10*time.Second, parseRetryAfter(now.Add(10*time.Second).Format(http.TimeFormat), now))
	require.Equal(t, time.Duration(0), parseRetryAfter("0", now))
	require.Equal(t, time.Duration(0), parseRetryAfter("garbage", now))
}
