// Package app 出站事件回调：订阅 CRUD + 投递终态分发。
//
// 分发是 best-effort：异步、带 HMAC-SHA256 签名与有界重试，任何失败只记日志，
// 绝不影响投递结果本身。
package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/logx"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/callback/domain"
	"github.com/yi-nology/octopus/internal/modules/callback/port"
	channelport "github.com/yi-nology/octopus/internal/modules/channel/port"
	deliverydomain "github.com/yi-nology/octopus/internal/modules/delivery/domain"
	botwasm "github.com/yi-nology/octopus/pkg/botplugin/wasm"
)

var log = logx.Delegating("callback")

// TerminalHook 与 delivery port.TerminalHook 同形（app 直接实现，避免反向依赖）。
type TerminalHook interface {
	OnSendTerminal(ctx context.Context, job *deliverydomain.Job)
}

var _ TerminalHook = (*App)(nil)

type App struct {
	repo     port.WebhookRepository
	cipher   channelport.Cipher
	channels channelport.Reader
	ids      id.Generator
	clock    clock.Clock
	wg       sync.WaitGroup // 在途回调分发（优雅停机排队）
}

func New(repo port.WebhookRepository, cipher channelport.Cipher, channels channelport.Reader,
	ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, cipher: cipher, channels: channels, ids: ids, clock: clk}
}

type WebhookDTO struct {
	ID            string    `json:"id"`
	URL           string    `json:"url"`
	OnSuccess     bool      `json:"on_success"`
	OnFailure     bool      `json:"on_failure"`
	AllowLoopback bool      `json:"allow_loopback"`
	Enabled       bool      `json:"enabled"`
	HasSecret     bool      `json:"has_secret"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func toDTO(w *domain.Webhook) WebhookDTO {
	return WebhookDTO{
		ID: w.PublicID, URL: w.URL, OnSuccess: w.OnSuccess, OnFailure: w.OnFailure,
		AllowLoopback: w.AllowLoopback, Enabled: w.Enabled, HasSecret: w.Secret != "" || len(w.SecretCipher) > 0,
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

type CreateCommand struct {
	OwnerID       string
	URL           string
	OnSuccess     bool
	OnFailure     bool
	AllowLoopback bool
	Secret        string // 可选：留空自动生成（whsec_+32hex）
}

// Create 建订阅；返回 DTO 与明文签名密钥（仅此一次）。
func (a *App) Create(ctx context.Context, cmd CreateCommand) (*WebhookDTO, string, error) {
	cmd.URL = strings.TrimSpace(cmd.URL)
	if err := domain.ValidateConfig(cmd.URL, cmd.OnSuccess, cmd.OnFailure); err != nil {
		return nil, "", kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	if err := domain.ValidateSecret(cmd.Secret); err != nil {
		return nil, "", kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	secret := cmd.Secret
	if secret == "" {
		generated, gerr := domain.NewSecret()
		if gerr != nil {
			return nil, "", kerrors.Wrap(kerrors.CodeInternal, "generate webhook secret", gerr)
		}
		secret = generated
	}
	ct, version, err := a.cipher.Encrypt([]byte(secret))
	if err != nil {
		return nil, "", kerrors.Wrap(kerrors.CodeInternal, "encrypt secret failed", err)
	}
	now := a.clock.Now()
	w := &domain.Webhook{
		PublicID: a.ids.New(), OwnerID: cmd.OwnerID, URL: cmd.URL,
		Secret: secret, SecretCipher: ct, SecretKeyVersion: version,
		OnSuccess: cmd.OnSuccess, OnFailure: cmd.OnFailure,
		AllowLoopback: cmd.AllowLoopback, Enabled: true,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := a.repo.Create(ctx, w); err != nil {
		return nil, "", err
	}
	dto := toDTO(w)
	return &dto, secret, nil
}

// UpdateCommand PATCH 语义：指针字段 nil = 保持原值（显式 false/空串才覆盖）。
type UpdateCommand struct {
	OwnerID       string
	PublicID      string
	URL           *string
	OnSuccess     *bool
	OnFailure     *bool
	AllowLoopback *bool
	Enabled       *bool
	Secret        string // 非空 = 轮换
}

func (a *App) Update(ctx context.Context, cmd UpdateCommand) (*WebhookDTO, error) {
	w, err := a.repo.GetByPublicID(ctx, cmd.OwnerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	url, onSuccess, onFailure := w.URL, w.OnSuccess, w.OnFailure
	if cmd.URL != nil {
		url = strings.TrimSpace(*cmd.URL)
	}
	if cmd.OnSuccess != nil {
		onSuccess = *cmd.OnSuccess
	}
	if cmd.OnFailure != nil {
		onFailure = *cmd.OnFailure
	}
	if err := domain.ValidateConfig(url, onSuccess, onFailure); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	if err := domain.ValidateSecret(cmd.Secret); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)
	}
	w.URL = url
	w.OnSuccess = onSuccess
	w.OnFailure = onFailure
	if cmd.AllowLoopback != nil {
		w.AllowLoopback = *cmd.AllowLoopback
	}
	if cmd.Enabled != nil {
		w.Enabled = *cmd.Enabled
	}
	if cmd.Secret != "" {
		ct, version, err := a.cipher.Encrypt([]byte(cmd.Secret))
		if err != nil {
			return nil, kerrors.Wrap(kerrors.CodeInternal, "encrypt secret failed", err)
		}
		w.Secret = cmd.Secret
		w.SecretCipher = ct
		w.SecretKeyVersion = version
	}
	w.UpdatedAt = a.clock.Now()
	if err := a.repo.Update(ctx, w); err != nil {
		return nil, err
	}
	dto := toDTO(w)
	return &dto, nil
}

func (a *App) List(ctx context.Context, ownerID string, all bool, page pagination.Page) (pagination.Result[WebhookDTO], error) {
	rows, total, err := a.repo.List(ctx, ownerID, all, page.Page, page.Size)
	if err != nil {
		return pagination.Result[WebhookDTO]{}, err
	}
	items := make([]WebhookDTO, 0, len(rows))
	for _, w := range rows {
		items = append(items, toDTO(w))
	}
	return pagination.Result[WebhookDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

// RotateSecret 生成并保存新签名密钥，返回明文（仅此一次）。
// 独立端点避免 PATCH 回显体既回订阅对象又回密钥造成契约分裂。
func (a *App) RotateSecret(ctx context.Context, ownerID, publicID string) (string, error) {
	w, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return "", err
	}
	secret, err := domain.NewSecret()
	if err != nil {
		return "", kerrors.Wrap(kerrors.CodeInternal, "generate webhook secret", err)
	}
	ct, version, err := a.cipher.Encrypt([]byte(secret))
	if err != nil {
		return "", kerrors.Wrap(kerrors.CodeInternal, "encrypt secret failed", err)
	}
	w.Secret = secret
	w.SecretCipher = ct
	w.SecretKeyVersion = version
	w.UpdatedAt = a.clock.Now()
	if err := a.repo.Update(ctx, w); err != nil {
		return "", err
	}
	return secret, nil
}

func (a *App) Delete(ctx context.Context, ownerID, publicID string) error {
	return a.repo.Delete(ctx, ownerID, publicID)
}

// Test 同步发一条 send.test 事件，返回上游 HTTP 状态（供管理台一键验证）。
func (a *App) Test(ctx context.Context, ownerID, publicID string) (int, error) {
	w, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return 0, err
	}
	secret, err := a.decryptSecret(w)
	if err != nil {
		return 0, err
	}
	body := a.marshalPayload(buildTestPayload(a.clock.Now()))
	status, err := a.post(ctx, *w, secret, domain.EventSendTest, body, 1)
	if err != nil && status > 0 {
		// 上游有响应但非 2xx：这是探测结果（handler 回 {upstream_status, ok:false}），
		// 不是平台错误——只有网络层失败（status==0）才上抛
		return status, nil
	}
	return status, err
}

// ---- 投递终态钩子 ----

// EventPayload 回调请求体（job 在 send.* 事件中必有）。
type EventPayload struct {
	Event     string       `json:"event"`
	Timestamp string       `json:"timestamp"`
	Job       *JobInfo     `json:"job,omitempty"`
	Channel   *ChannelInfo `json:"channel,omitempty"`
	Note      string       `json:"note,omitempty"`
}

type JobInfo struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	AttemptCount   int    `json:"attempt_count"`
	ErrorCode      string `json:"error_code,omitempty"`
	ErrorMessage   string `json:"error_message,omitempty"`
	ContentPreview string `json:"content_preview,omitempty"`
}

type ChannelInfo struct {
	ID   string `json:"id"`
	Type string `json:"type,omitempty"`
}

func buildTestPayload(now time.Time) EventPayload {
	return EventPayload{
		Event: domain.EventSendTest, Timestamp: now.UTC().Format(time.RFC3339),
		Note: "octopus test delivery",
	}
}

// OnSendTerminal 投递终态钩子：命中订阅则异步分发（best-effort）。
func (a *App) OnSendTerminal(ctx context.Context, job *deliverydomain.Job) {
	var event string
	switch job.Status {
	case deliverydomain.JobSucceeded:
		event = domain.EventSendSucceeded
	case deliverydomain.JobFailed:
		event = domain.EventSendFailed
	default:
		return
	}
	hooks, err := a.repo.ListMatching(ctx, job.OwnerID, event)
	if err != nil {
		log.Warn("callback hook lookup failed", "owner", job.OwnerID, "event", event, "error", err)
		return
	}
	if len(hooks) == 0 {
		return
	}
	payload := EventPayload{
		Event: event, Timestamp: a.clock.Now().UTC().Format(time.RFC3339),
		Job: &JobInfo{
			ID: job.PublicID, Status: string(job.Status), AttemptCount: job.AttemptCount,
			ErrorCode: job.LastErrorCode, ErrorMessage: job.LastErrorMessage,
			ContentPreview: truncate(job.Payload.Content, 2048),
		},
	}
	if snap, cerr := a.channels.GetSnapshotByID(ctx, job.ChannelID); cerr == nil && snap != nil {
		payload.Channel = &ChannelInfo{ID: snap.PublicID, Type: snap.Type}
	}
	body := a.marshalPayload(payload)
	quiet := context.WithoutCancel(ctx) // 分发自带 10s/次 ×3 次有界重试
	for _, wh := range hooks {
		wh := wh
		secret, derr := a.decryptSecret(wh)
		if derr != nil {
			log.Warn("callback secret decrypt failed", "webhook", wh.PublicID, "error", derr)
			continue
		}
		a.wg.Add(1)
		async.GoSafeWithContextLabeled(quiet, "callback-dispatch", func(context.Context) {
			defer a.wg.Done()
			a.dispatch(quiet, *wh, secret, event, body)
		})
	}
}

// Wait 等待在途回调分发完成（优雅停机；ctx 超时返回 ctx.Err()）。
func (a *App) Wait(ctx context.Context) error {
	done := make(chan struct{})
	async.GoSafe(func() {
		a.wg.Wait()
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// dispatch 单订阅分发：HMAC 签名 + 至多 3 次（1s/3s 退避）；4xx 视为集成方语义错误不重试。
func (a *App) dispatch(ctx context.Context, wh domain.Webhook, secret, event string, body []byte) {
	status, err := a.post(ctx, wh, secret, event, body, 3)
	if err != nil {
		// URL 可能内嵌 userinfo/query token：日志脱敏（只留 scheme+host+path）
		log.Warn("callback dispatch failed", "url", sanitizeURL(wh.URL), "event", event, "status", status, "error", err)
	}
}

// sanitizeURL 去掉 userinfo 与 query（日志脱敏用；解析失败回退占位符）。
func sanitizeURL(raw string) string {
	u, err := neturl.Parse(raw)
	if err != nil {
		return "(invalid url)"
	}
	u.User = nil
	u.RawQuery = ""
	return u.String()
}

// post 执行 POST（attempts 次），返回最后一次 HTTP 状态。
func (a *App) post(ctx context.Context, wh domain.Webhook, secret, event string, body []byte, attempts int) (int, error) {
	client := botwasm.OutboundClient(wh.AllowLoopback, 10*time.Second)
	deliveryID := a.ids.New()
	backoffs := []time.Duration{time.Second, 3 * time.Second}
	var lastErr error
	var retryAfter time.Duration
	status := 0
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := backoffs[attempt-1]
			if retryAfter > 0 {
				delay = retryAfter
			}
			if !sleepCtx(ctx, delay) {
				break
			}
		}
		req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(body))
		if rerr != nil {
			return 0, rerr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Octopus-Event", event)
		req.Header.Set("X-Octopus-Signature", "sha256="+hmacSHA256Hex([]byte(secret), body))
		req.Header.Set("X-Octopus-Delivery", deliveryID)
		resp, derr := client.Do(req)
		if derr != nil {
			lastErr = derr
			continue
		}
		status = resp.StatusCode
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if status >= 200 && status < 300 {
			return status, nil
		}
		lastErr = fmt.Errorf("upstream status %d", status)
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
			break // 4xx = 集成方语义错误，重试无意义
		}
		retryAfter = 0
		if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
			retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no attempt made")
	}
	return status, lastErr
}

// parseRetryAfter 解析 Retry-After（秒数或 HTTP-date），封顶 30s 防止恶意/异常值拖死分发。
func parseRetryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	var d time.Duration
	if secs, err := strconv.Atoi(header); err == nil {
		if secs <= 0 {
			return 0
		}
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(header); err == nil {
		if !t.After(now) {
			return 0
		}
		d = t.Sub(now)
	} else {
		return 0
	}
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}

func (a *App) decryptSecret(w *domain.Webhook) (string, error) {
	if w.Secret != "" {
		return w.Secret, nil
	}
	raw, err := a.cipher.Decrypt(w.SecretCipher, w.SecretKeyVersion)
	if err != nil {
		return "", kerrors.Wrap(kerrors.CodeCredentialDecryptFailed, "decrypt callback secret failed", err)
	}
	return string(raw), nil
}

func (a *App) marshalPayload(p EventPayload) []byte {
	b, _ := json.Marshal(p)
	return b
}

func hmacSHA256Hex(key, msg []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write(msg)
	return hex.EncodeToString(m.Sum(nil))
}

// truncate 按字节上限截断且不破坏 UTF-8（回退到 rune 边界），附省略号。
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
