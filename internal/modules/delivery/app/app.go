package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oekit/logx"

	"github.com/yi-nology/octopus/internal/kernel/pagination"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	channelport "github.com/yi-nology/octopus/internal/modules/channel/port"
	"github.com/yi-nology/octopus/internal/modules/delivery/domain"
	"github.com/yi-nology/octopus/internal/modules/delivery/port"
	templateport "github.com/yi-nology/octopus/internal/modules/template/port"
)

type EnqueueCommand struct {
	OwnerID        string
	ChannelID      string
	TemplateID     string
	Variables      map[string]any
	IdempotencyKey string
	MediaID        string // 可选：附件 public_id，渲染后以 base64 进 payload metadata
}

type JobDTO struct {
	ID               string    `json:"id"`
	Status           string    `json:"status"`
	AttemptCount     int       `json:"attempt_count"`
	LastErrorCode    string    `json:"last_error_code,omitempty"`
	LastErrorMessage string    `json:"last_error_message,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type AttemptDTO struct {
	AttemptNo       int    `json:"attempt_no"`
	Status          string `json:"status"`
	HTTPStatus      *int   `json:"http_status,omitempty"`
	DurationMS      int    `json:"duration_ms"`
	ErrorCode       string `json:"error_code,omitempty"`
	ResponseExcerpt string `json:"response_excerpt,omitempty"`
}

type JobDetailDTO struct {
	JobDTO
	Attempts []AttemptDTO `json:"attempts"`
}

type App struct {
	jobs      port.JobRepository
	attempts  port.AttemptRepository
	channels  channelport.Reader
	templates templateport.Renderer
	notifier  port.Notifier
	ids       id.Generator
	clock     clock.Clock
	policy    domain.RetryPolicy
	terminal  port.TerminalHook
	media     port.MediaResolver
}

const (
	maxPayloadContentBytes = 2 << 20 // 模板渲染输出上限 1MiB；留足包装余量
	maxIdempotencyKeyRunes = 128
)

var log = logx.Delegating("delivery")

func validateContent(content string) error {
	if strings.TrimSpace(content) == "" {
		return kerrors.New(kerrors.CodeInvalidArgument, "content is required")
	}
	if len(content) > maxPayloadContentBytes {
		return kerrors.New(kerrors.CodeInvalidArgument, "content too large")
	}
	return nil
}

func normalizeIdempotencyKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if utf8.RuneCountInString(key) > maxIdempotencyKeyRunes || strings.ContainsAny(key, "\r\n\x00") {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "invalid idempotency key")
	}
	return key, nil
}

// WithMediaResolver 挂附件读取（media app；nil = 不支持 media_id）。
func (a *App) WithMediaResolver(r port.MediaResolver) *App {
	a.media = r
	return a
}

// mediaMeta media_id → payload Metadata（base64 供 WASM 出站）；无 media 返回 nil。
func (a *App) mediaMeta(ctx context.Context, ownerID, mediaID string) (map[string]any, error) {
	if mediaID == "" || a.media == nil {
		return nil, nil
	}
	b64, name, ctype, err := a.media.ResolveBase64(ctx, ownerID, mediaID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"media_base64": b64, "media_name": name, "media_content_type": ctype,
	}, nil
}

// WithTerminalHook 挂投递终态回调（callback 模块；nil 安全）。
func (a *App) WithTerminalHook(h port.TerminalHook) *App {
	a.terminal = h
	return a
}

// notifyTerminal 终态通知：hook 异常/panic 不得影响投递结果或打崩 worker。
func (a *App) notifyTerminal(ctx context.Context, j *domain.Job) {
	if a.terminal == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			log.Error("terminal hook panic recovered", "job", j.PublicID, "panic", r)
		}
	}()
	a.terminal.OnSendTerminal(ctx, j)
}

func New(jobs port.JobRepository, attempts port.AttemptRepository, channels channelport.Reader,
	templates templateport.Renderer, notifier port.Notifier, ids id.Generator, clk clock.Clock,
	policy domain.RetryPolicy) *App {
	return &App{
		jobs: jobs, attempts: attempts, channels: channels, templates: templates,
		notifier: notifier, ids: ids, clock: clk, policy: policy,
	}
}

func (a *App) Enqueue(ctx context.Context, cmd EnqueueCommand) (*JobDTO, error) {
	if strings.TrimSpace(cmd.ChannelID) == "" || strings.TrimSpace(cmd.TemplateID) == "" {
		return nil, kerrors.New(kerrors.CodeInvalidArgument, "channel_id and template_id are required")
	}
	idemKey, err := normalizeIdempotencyKey(cmd.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	cmd.IdempotencyKey = idemKey
	ch, err := a.channels.GetSnapshot(ctx, cmd.OwnerID, cmd.ChannelID)
	if err != nil {
		return nil, err
	}
	if ch.Status != "enabled" {
		return nil, kerrors.New(kerrors.CodeChannelDisabled, "channel is disabled")
	}
	content, err := a.templates.RenderByID(ctx, cmd.OwnerID, cmd.TemplateID, cmd.Variables)
	if err != nil {
		return nil, err
	}
	if err := validateContent(content); err != nil {
		return nil, err
	}
	meta, err := a.mediaMeta(ctx, cmd.OwnerID, cmd.MediaID)
	if err != nil {
		return nil, err
	}
	now := a.clock.Now()
	j := domain.NewJob(a.ids.New(), cmd.OwnerID, ch.ID, cmd.IdempotencyKey,
		domain.Payload{Content: content, Format: "text", Metadata: meta}, a.policy.MaxAttempts, now)
	if err := a.jobs.Create(ctx, j); err != nil {
		if kerrors.CodeOf(err) == kerrors.CodeIdempotencyConflict && cmd.IdempotencyKey != "" {
			existing, getErr := a.jobs.GetByIdempotency(ctx, ch.ID, cmd.IdempotencyKey)
			if getErr == nil && existing != nil {
				return toJobDTO(existing), nil
			}
		}
		return nil, err
	}
	return toJobDTO(j), nil
}

// QuickEnqueue 免模板直发：内容已由调用方渲染完成（ingress 默认模板/升级重发），
// 走同一条 outbox 链路，TemplateID 为空。
func (a *App) QuickEnqueue(ctx context.Context, ownerID, channelPublicID, content string) (*JobDTO, error) {
	return a.quickEnqueue(ctx, ownerID, channelPublicID, content, "")
}

// QuickEnqueueMedia 免模板直发 + 媒体附件（管理台快速发送/集成方 ext 用；
// 内部链路（ingress 升级重发、digest、IM 回执）继续走无媒体的 QuickEnqueue）。
func (a *App) QuickEnqueueMedia(ctx context.Context, ownerID, channelPublicID, content, mediaID string) (*JobDTO, error) {
	return a.quickEnqueue(ctx, ownerID, channelPublicID, content, mediaID)
}

func (a *App) quickEnqueue(ctx context.Context, ownerID, channelPublicID, content, mediaID string) (*JobDTO, error) {
	if strings.TrimSpace(channelPublicID) == "" {
		return nil, kerrors.New(kerrors.CodeInvalidArgument, "channel_id is required")
	}
	if err := validateContent(content); err != nil {
		return nil, err
	}
	ch, err := a.channels.GetSnapshot(ctx, ownerID, channelPublicID)
	if err != nil {
		return nil, err
	}
	if ch.Status != "enabled" {
		return nil, kerrors.New(kerrors.CodeChannelDisabled, "channel is disabled")
	}
	meta, err := a.mediaMeta(ctx, ownerID, mediaID)
	if err != nil {
		return nil, err
	}
	now := a.clock.Now()
	j := domain.NewJob(a.ids.New(), ownerID, ch.ID, "",
		domain.Payload{Content: content, Format: "text", Metadata: meta}, a.policy.MaxAttempts, now)
	if err := a.jobs.Create(ctx, j); err != nil {
		return nil, err
	}
	return toJobDTO(j), nil
}

func (a *App) ProcessJob(ctx context.Context, id uint64) error {
	j, err := a.jobs.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if j.Status != domain.JobProcessing {
		return nil
	}
	ch, err := a.channels.GetSnapshotByID(ctx, j.ChannelID)
	if err != nil {
		// 读取通道失败（DB/解密瞬态错误）不判终态：返回错误让 job 留待陈旧回收重试，
		// 否则一次瞬态读失败会把消息永久标 failed。
		return err
	}
	if ch == nil || ch.Status != "enabled" {
		return a.fail(ctx, j, "channel_unavailable", "channel unavailable")
	}

	start := a.clock.Now()
	res, sendErr := a.notifier.Send(ctx, ch.Type, merge(ch.Config, ch.Secret), port.Message{
		Content: j.Payload.Content, Format: j.Payload.Format, Metadata: j.Payload.Metadata,
	})
	finish := a.clock.Now()
	durationMS := int(finish.Sub(start).Milliseconds())

	// 成功必须带合法 2xx/3xx 状态码：插件漏填 status_code（0）不得被当成成功。
	ok := sendErr == nil && res.StatusCode >= 200 && res.StatusCode < 400
	status := domain.AttemptSuccess
	code, msg, retryable := "", "", false
	result := "success"
	if !ok {
		status = domain.AttemptFailed
		code, msg, retryable = classify(sendErr, res)
		result = "failure"
	}
	sendTotal.WithLabelValues(ch.Type, result).Inc()
	sendDuration.WithLabelValues(ch.Type).Observe(finish.Sub(start).Seconds())
	httpStatus := res.StatusCode
	if aerr := a.attempts.CreateAttempt(ctx, domain.NewAttempt(j.ID, attemptNo(j), status, httpStatus, durationMS,
		truncate(res.Body, 2048), code, msg, start, finish)); aerr != nil {
		log.Warn("delivery attempt record failed", "job", j.PublicID, "error", aerr)
	}

	if ok {
		if err := a.jobs.MarkSucceeded(ctx, j.ID, finish); err != nil {
			return err
		}
		j.Status = domain.JobSucceeded
		a.notifyTerminal(ctx, j)
		return nil
	}
	if !retryable || j.AttemptCount >= j.MaxAttempts {
		if err := a.jobs.MarkFailed(ctx, j.ID, finish, code, msg); err != nil {
			return err
		}
		j.Status = domain.JobFailed
		a.notifyTerminal(ctx, j)
		return nil
	}
	next := finish.Add(a.policy.Delay(j.AttemptCount, res.RetryAfter))
	return a.jobs.ScheduleRetry(ctx, j.ID, next, code, msg)
}

// ListJobs 发送历史（Sends 页）：owner scope + status 过滤 + 分页。
func (a *App) ListJobs(ctx context.Context, ownerID string, status string, page pagination.Page) (pagination.Result[JobDTO], error) {
	rows, total, err := a.jobs.ListByOwner(ctx, ownerID, status, page.Page, page.Size)
	if err != nil {
		return pagination.Result[JobDTO]{}, err
	}
	items := make([]JobDTO, 0, len(rows))
	for _, j := range rows {
		items = append(items, *toJobDTO(j))
	}
	return pagination.Result[JobDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) Get(ctx context.Context, ownerID, publicID string) (*JobDetailDTO, error) {
	j, err := a.jobs.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return nil, err
	}
	attempts, err := a.attempts.ListByJobID(ctx, j.ID)
	if err != nil {
		return nil, err
	}
	detail := &JobDetailDTO{JobDTO: *toJobDTO(j), Attempts: []AttemptDTO{}}
	for _, at := range attempts {
		detail.Attempts = append(detail.Attempts, toAttemptDTO(at))
	}
	return detail, nil
}

func (a *App) fail(ctx context.Context, j *domain.Job, code, msg string) error {
	now := a.clock.Now()
	if aerr := a.attempts.CreateAttempt(ctx, domain.NewAttempt(j.ID, attemptNo(j), domain.AttemptFailed, 0, 0,
		"", code, msg, now, now)); aerr != nil {
		log.Warn("delivery attempt record failed", "job", j.PublicID, "error", aerr)
	}
	if err := a.jobs.MarkFailed(ctx, j.ID, now, code, msg); err != nil {
		return err
	}
	j.Status = domain.JobFailed
	a.notifyTerminal(ctx, j)
	return nil
}

func classify(err error, res port.Result) (code, msg string, retryable bool) {
	msg = truncate(stringsOrEmpty(err), 512)
	if msg == "" {
		msg = truncate(res.Body, 512)
	}
	switch {
	case res.StatusCode == 429:
		return "rate_limited", msg, true
	case res.StatusCode >= 500:
		return "upstream_error", msg, true
	case res.StatusCode >= 400:
		return "upstream_error", msg, false
	case err != nil:
		return "network_error", msg, true
	default:
		return "upstream_error", msg, false
	}
}

func stringsOrEmpty(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func attemptNo(j *domain.Job) int {
	if j.AttemptCount > 0 {
		return j.AttemptCount
	}
	return 1
}

func merge(public, secret map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range public {
		out[k] = v
	}
	for k, v := range secret {
		out[k] = v
	}
	return out
}

// truncate 按字节上限截断且不破坏 UTF-8（回退到 rune 边界）：
// CJK/emoji 内容在字节中点截断会产生无效 UTF-8——MySQL utf8mb4 入库直接报错，
// JSON 序列化则变成替换符。
func truncate(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func toJobDTO(j *domain.Job) *JobDTO {
	return &JobDTO{
		ID: j.PublicID, Status: string(j.Status), AttemptCount: j.AttemptCount,
		LastErrorCode: j.LastErrorCode, LastErrorMessage: j.LastErrorMessage, CreatedAt: j.CreatedAt,
	}
}

func toAttemptDTO(a *domain.Attempt) AttemptDTO {
	return AttemptDTO{
		AttemptNo: a.AttemptNo, Status: string(a.Status), HTTPStatus: a.HTTPStatus,
		DurationMS: a.DurationMS, ErrorCode: a.ErrorCode, ResponseExcerpt: a.ResponseExcerpt,
	}
}
