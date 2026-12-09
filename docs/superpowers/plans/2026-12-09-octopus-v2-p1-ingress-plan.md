# octopus-v2 P1 Plan — Ingress & Routing

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans。按 task 顺序执行，每 task 结束 `go test ./...` 全绿并 commit。

**Spec:** `docs/superpowers/specs/2026-12-09-octopus-v2-p1-ingress-design.md`

## Task 1: template.RenderText + delivery.QuickEnqueue + /sends/quick

- `templateapp.App.RenderText(ctx, content, vars)`：复用 P0 渲染器（missingkey=error），不带 owner scope。
- `deliveryapp.App.QuickEnqueue(ctx, ownerID, channelPublicID, content string) (*JobDTO, error)`：channel snapshot + enabled 校验 + `domain.NewJob`（TemplateID nil），payload content 直发。
- HTTP：`POST /api/v1/sends/quick` `{channel_id, content}` → 202。
- 测试：QuickEnqueue disabled channel 报错；handler 202。

## Task 2: ingress domain（纯逻辑）

`internal/modules/ingress/domain`：
- `rules.go`：`Rule/RuleMatch/RuleAction/RuleDedup/RuleSilence/RuleEscalate`（JSON tags 同 spec）；`FirstMatchingRule(rules, Event, vars)`；`IsSilenced(rule, vars, now)`；`ApplyEnrich(rule, vars)`；`DedupFingerprint(groupBy, vars, fallback)`（sha256 排序键值）；`ActionApplicable`；`ValidateRules(cfg Config)`（expr compile、until RFC3339、group_by 非空）。
- `expr.go`：`EvalBool(src, vars) (bool, error)`（expr-lang，类型缺失容错：env(...) → true，缺变量返回 error 由调用方当 false）。
- `event.go`：`Event`、`Config`（targets/default_template_id/severity_filter/ignore_resolved）。
- 测试：match 各字段、labels 子集、expr、silence until 过期、enrich 命中/未命中、fp 稳定性、规则校验。

## Task 3: source parsers

`internal/modules/ingress/adapter/source`：
- `Registry`：`Get(source) (Parser, bool)`；`Parser{Parse(raw []byte) (domain.Event, error)}`
- `prometheus.go`（兼容 alertmanager v4 + grafana flavor）：vars = 通用字段 + commonLabels 合入 + 首 alert labels/annotations 平铺 + annotations 全集平铺；fp 默认首 alert fingerprint，否则 sha256(alertname|instance)；default template 双态渲染 firing/resolved。
- `zeus.go`：task/run 平铺为 taskName/taskId/taskCron/taskUrl/runId/error/httpStatus/durationMs/consecutiveFailures/event；fp = `zeus:<taskId>`；恒 firing。
 firing。
- `agent.go`：event→status 映射（session_end/task_complete→resolved，其余 firing）；vars 平铺 extra 键；fp = `agent:<session_id|hash>`。
- 各源 default template 常量（对齐 v1 文案）。
- 测试：三类载荷 golden 断言 vars/fp/status。

## Task 4: mysql adapter（ingests + alert_tickets）

- `IngestModel`（token 唯一索引、config_json JSON、status）+ `TicketModel`（unique(ingest_id,fingerprint)、index(status,last_notified_at)、escalate_targets_json、指针时间列）。
- `IngestRepository`：Create（token 冲突→ErrTokenConflict）/Update/GetByID/GetByPublicID/GetByToken/List/Archive；config JSON 编解码。
- `TicketRepository`：Create/Update/GetByID/GetByPublicID/FindByFingerprint/List(filter)/IncrementSuppressed（原子 `gorm.Expr`）/Resolve（status+resolved_at）/EscalateDue(before, now, limit)（firing 且 targets 非空且 count<max 且 next ≤ now）/MarkEscalated(id, now)。
- 迁移 ID `20261209_04_ingress`；测试：scope、fingerprint 唯一、IncrementSuppressed 原子性、EscalateDue 过滤。

## Task 5: ingress app

- CRUD：Create（token=ULID、config 校验 + targets/template 归属校验）/Update/Get/List/Archive/RotateToken。
- `HandleIngest(ctx, token, templateOverride string, body []byte, now) (*Result, error)`：parser→pipeline（Task 2 语义 1–8）→ QuickEnqueue→ ticket upsert/close → `{accepted, suppressed, ticketPublicID, reason}`。
- `ListTickets/GetTicket/ResolveTicket`（owner scope，admin 全量）。
- `EscalateTick(ctx, now, limit)`：EscalateDue → `⏰ [升级提醒 xN] ` + last_message 逐通道 QuickEnqueue → MarkEscalated；QuickEnqueue 失败记日志不阻断其余工单/通道。
- 测试：fake repos/parser/deliverer/renderer；覆盖 silence/enrich/dedup 抑制与放行（suppressedCount 透出）/resolved 关单/默认规则 severity+ignore_resolved/escalate tick（超期重发、限次、前缀）。

## Task 6: transport http + auth skip + keyedlimiter

- `internal/platform/keyedlimiter`：oekit `KeyedLimiterOf` 薄适配（NormRate/AllowWithRetryAfter/表满建议值/Reset），照 v1 keyedlimiter 口径。
- auth middleware：skip 前缀 `/api/v1/ingest/`（免身份；auth middleware 按前缀判断，非固定路径）。
- HTTP：ingests CRUD/rotate、`POST /api/v1/ingest/{token}`：免身份，keyed 限速超限返回 429 包络 + Retry-After 头、tickets list/get/resolve；`?template_id=` query 透传。
- 测试：CRUD 全链路（SQLite）、token rotate、ingest 端点免身份 + 限速 429、tickets resolve、`?template_id=` 覆盖渲染。

## Task 7: escalate worker + main wiring + E2E

- `internal/modules/ingress/adapter/worker`：`EscalateWorker{app, interval 30s}`，`Run`（async.Supervise 口径）/`Tick`。
- `migrations.All()` += ingress；main 装配 keyedlimiter、ingress handler、escalate worker（`async.Supervise`）。
- `tests/e2e/ingress_test.go`：建 ingest（prometheus + dedup 300s + escalate 1min/max2 + expr match）→ 推载荷×2（第二次 suppressed）→ 工单 firing、jobs 一批 → 推 resolved → 工单 resolved →（可选）快进时间验证 escalate tick（fake clock 不易注入则跳过快进，用 after_minutes=0 + last_notified 即刻到期）。
- 验证 OpenAPI 增补（ingests/tickets/ingest/quick）。

## Task 8: docs + final verify

- README：ingest 端点、规则示例、工单 API。
- AGENTS.md：ingress 模块、免身份前缀、升级 worker。
- `gofmt`/`go vet`/`go test -race ./...`/staticcheck/govulncheck 全绿，逐 task commit。

## Self-review

- ingress 不 import delivery（走 port.Deliverer）；delivery 无反向依赖。
- 所有外部 ID 均为 ULID；token 明文存储的取舍写入 README 安全节。
- 归属校验在保存期（targets/template/rules 引用），投递期不校验（系统身份）。
- expr 缺变量/类型错误 → 条件视为 false，不 500。
