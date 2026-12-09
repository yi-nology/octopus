# octopus-v2 P2 Plan — Agent Collaboration

> **For agentic workers:** superpowers:executing-plans。每 task 结束 `go test ./...` 全绿并 commit。

**Spec:** `docs/superpowers/specs/2026-12-09-octopus-v2-p2-agent-design.md`

## Task 1: agent domain（状态机纯逻辑）

`internal/modules/agent/domain/session.go`：
- 状态/优先级常量；`EventState(event) (state, reminderWorthy)`；`DefaultPriority(event, explicit)`。
- `Session` 实体 + `ApplyEvent(ev Vars: sessionId/agent/event/priority/title/message/project/branch/model, content, rule, now)`（新事件重置 ack/提醒计数；waiting 进入时清 ack）；`AppendHint(content)`（waiting 态提示行，含 public_id + confirm 端点）；`Confirm(action approve|deny|done, reason, operator, now)`；`DueForReminder(now)`。
- `errors.go`：ErrNotFound / ErrInvalidAction / ErrNotWaiting 等。
- 测试：事件映射、优先级覆盖、ApplyEvent 重置语义、hint 只在 waiting、Confirm 三动作 + 非法动作、DueForReminder（waiting+未 ack+到期+限次）。

## Task 2: agent mysql adapter + 迁移

- `SessionModel`（unique(owner_id, session_id)、index(owner_id,state)、index(reminder_worthy)、JSON targets、指针时间列）+ 迁移 `20261209_05_agent`；`migrations.All()` += agent。
- `SessionRepository`：Create（撞唯一键回读返回既有）/Update/GetByID/GetByPublicID/FindBySessionID/List(filter)/ReminderDue（SQL 预筛 `reminder_worthy AND acked_at IS NULL AND escalate_after_min>0`，domain 精判）/MarkReminded。
- 测试：scope、unique 兜底、ReminderDue 过滤与精判、MarkReminded。

## Task 3: ingress SessionHook + agent app

- `ingress/port` 增加 `SessionHook`；ingress app `WithSessionHook` setter + 管线调用（渲染后/投递前，仅 agent+sessionId）；`IngestResult` 增加 `session_id`；ingress app 测试补 hook 行为。
- `internal/modules/agent/port`：`ReminderSender`（同 ingress Deliverer 口径）。
- agent `app`：`PrepareAgentNotification`（hook 实现：upsert 会话、waiting 追加 hint、快照 escalate）、`Confirm`（owner scope）、`List/Get`、`EscalateTick`（重发 `⏰ [提醒 xN] `+last_notification 到 escalate targets，MarkReminded）。
- 测试（fake repos/sender）：waiting 事件 hint + escalate 快照、running 事件无 hint、done→新事件续期重置、confirm 三动作 + ack 元数据、EscalateTick 到期/限次/停止。

## Task 4: agent HTTP + ack 轮询

- `GET /api/v1/agent/sessions`（filters+分页）、`GET /{id}`、`POST /{id}/confirm`。
- `GET /api/v1/ingest/{token}/agent/ack?session_id=`：免身份（auth 前缀已覆盖）+ ingest limiter；ingest repo 需要 `GetByToken`（已有）；agent app `Ack(ctx, ownerID, sessionID)`。
- 测试：confirm 全动作 + owner scope 403 语义（他人会话 404 收敛）、ack 三态（404 / null / 返回）。

## Task 5: worker + main 装配 + E2E

- agent `adapter/worker`：`ReminderWorker`（30s）。
- main：agent repo/app/worker 装配，`ingressApp.WithSessionHook(agentApp)`，注册 agent handler。
- `tests/e2e/agent_test.go`：onebot 通道 + agent ingest → permission_request（提示行 + 出站）→ confirm approve → ack approve → deny 路径 → reminder tick 到期前/后。
- OpenAPI 增补 agent_sessions/confirm/ack。

## Task 6: docs + final verify

- README（会话闭环 + hook 脚本契约说明）、AGENTS.md（agent 模块、IM 指令延后说明）。
- `gofmt`/vet/`go test -race ./...`/staticcheck/govulncheck 全绿；逐 task commit。
