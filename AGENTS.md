# AGENTS.md (octopus)

## Project

Greenfield rewrite of octopus: messaging templates + delivery orchestration.
Go 1.27.5, Hertz, GORM (MySQL 8 / SQLite), oekit infrastructure, wazero WASM
bot plugins.

The v1 repo (github.com/yi-nology/octopus) remains the feature reference. This
repo intentionally has no data migration from v1.

## Commands

```bash
make build          # bin/octopusd + bin/octopus-migrate
make bots           # build plugins/bots/{webhook,feishu_bot,telegram,onebot}.wasm
make run            # bots + migrate + serve :8080 (SQLite)
make test           # go test ./...
make test-race      # go test -race ./...
make lint           # vet + staticcheck + govulncheck
```

`octopus-migrate` is the only migration entrypoint; `octopusd` never
auto-migrates.

Config lives in `etc/config-{env}.yaml` (local / prod), loaded by
`oekit/core/config` `LoadBootstrap` in strict mode (`-env` / `OCTOPUS_ENV` selects env;
env vars override YAML through struct `env` tags + `ApplyEnvOverlay`, optional `.env`
via `LoadDotEnv`). Defaults are struct `default` tags. Logging uses `oekit/logx`
(`log.level` in YAML / `LOG_LEVEL` env; stdlib slog is bridged via `logx.SlogHandler`).

## Layout

```
cmd/octopusd             composition root
cmd/octopus-migrate      gormigrate runner
internal/kernel          errors / ids / clock / pagination / transaction
internal/platform        config / database / httpserver / auth
internal/modules/channel    domain/app/port/adapter/transport (vertical slice)
internal/modules/template   domain/app/port/adapter/transport
internal/modules/delivery   domain/app/port/adapter/transport + outbox worker
internal/modules/ingress    ingest endpoints / routing rules / alert tickets / escalate worker
internal/modules/agent      agent session state machine / HTTP confirm / token-gated ack / reminder worker
internal/modules/inbox      inbox items / digest configs / digest worker
internal/modules/subscriber    subscriber preferences / quiet window / subscriber->channel resolve
internal/modules/apikey     API keys (sha256-only storage) / APIKeyAuth middleware / management API
internal/modules/ext           integrator surface: /api/v1/ext/send/quick + /ext/agent/ack
internal/modules/callback   outbound delivery webhooks: HMAC-signed terminal-event callbacks
internal/modules/media       attachments: multipart upload -> BLOB row (<=5MiB), owner-scoped
internal/modules/receive     bidirectional bot receive loops / IM commands / inbox recording
frontend                       Vue3+TS+Vite admin SPA; pnpm only (no npm); build -> ../web/dist
web                            go:embed of frontend dist; served via spa.NoRoute handler
pkg/botplugin            manifest/message/ABI types
pkg/botplugin/wasm       wazero host: loader, pool, ABI, HTTP imports, guard, receive loops
sdk/go/botplugin         plugin-side SDK; exports the ABI (optional Receiver)
bots/<name>              bot main packages (init -> Serve); 20 bots（P6/P7/P8 批次后）
internal/testkit/fixtures  test-only bots (longpoll receive fixture)
tests/e2e                cross-module + WASM E2E
api/openapi              HTTP contract
```

Dependency rule: modules only import another module's `port`; `platform` never
imports `modules`; bot plugins never import `internal/...`.

## HTTP / auth

- `/api/v1/*` envelope `{"data":...,"error":...,"request_id":"..."}`.
- IDs in paths are ULIDs (`public_id`), never internal BIGINT.
- Identity comes from gateway headers `X-Auth-User-Id` / `X-Auth-Username` /
  `X-Auth-Role-Ids`; `auth.dev_user_id` is local-only. Missing identity (and no
  dev user) -> 401.
- Skip identity: `/healthz`/`/readyz`/`/metrics`, **all non-API paths** (SPA
  static assets + openapi — data plane is entirely under `/api/*`), the token
  ingest families `/api/v1/ingest/*` and `/api/v1/ingest-*` (dialects; note
  `/api/v1/ingest` without a separator would swallow the `/ingests` management
  API), and `/api/v1/ext/*`.
- Non-admin scope is `owner_id`; admin is `auth.admin_role_ids`.

## Frontend（P5）

- `make frontend`（pnpm install + build）→ `web/dist` → `go:embed` → served by
  `internal/platform/spa` via `h.NoRoute`（API/health 路径不受影响；深链回 index.html）。
- dist is NOT committed (.gitignore keeps only .gitkeep); build order matters:
  frontend before `go build`（本地 `make build` 已带依赖；CI 有独立 frontend job）。
- Dev identity: Settings page stores `X-Auth-User-Id` in localStorage, sent on
  every request; production identity comes from the zeus gateway.
- 本机无 npm，只有 pnpm（homebrew node v26）；CI 用 pnpm/action-setup@v6。

## API keys / ext surface（P4）

- Plaintext keys are returned once at creation; DB stores sha256 only, with an
  `ok_`+9hex prefix column for O(1) candidate lookup. Hash compare uses
  `hmac.Equal` (constant time); missing/disabled keys share one 401 semantics.
- `APIKeyAuth` middleware strips inbound `X-Auth-*` headers BEFORE injecting
  the key owner identity (free-auth paths are client-forgeable); per-key token
  bucket (rate_limit_per_min, default 60, burst 10) returns 429+Retry-After.
- `/api/v1/ext/*` is auth-free at the gateway layer (skip prefix) and protected
  solely by the middleware; last_used_at write-back is throttled to 60s.

## Inbox & subscribers（P3）

- Inbox items are recorded per delivered ingest event via the optional
  `WithInboxRecorder` hook (suppressed/silenced/filtered events are NOT boxed).
- Subscriber resolution merges rule-action `subscribers` into the channel set
  (dedup); unknown/disabled subscribers silently skipped; urgent bypasses the
  quiet window (overnight windows supported, start==end = disabled).
- 免打扰窗口是**墙钟口径**（前端按 HH:MM 填分钟偏移）：按 YAML `timezone`
  （IANA 名，默认 UTC，启动期 `Config.Location()` fail-fast 校验）解释，
  否则非 UTC 部署窗口整体偏移（如北京用户 22:00 设成 UTC 22:00=北京 06:00）。
- Digest: hourly worker aggregates undigested items since `last_digest_at`
  (max 50 shown + "另有 N 条"), renders via bound template or the built-in
  default, sends through the outbox, and marks items only on success.
- `bool` columns must NOT carry a gorm `default:` tag (zero value would be
  omitted on INSERT and silently flip to the DB default — v1 lesson).

## Agent sessions（P2）

- Agent events flow through the ingress pipeline (source=agent); events with
  `session_id` aggregate into `agent_sessions` via an optional `SessionHook`
  (`ingressApp.WithSessionHook(agentApp)`).
- Waiting notifications get a confirm hint appended before delivery; the
  matched rule's `escalate` section is snapshotted for reminders.
- Confirm = approve→running / deny→done(+reason) / done→done; ack metadata
  (`last_ack_action`) feeds the agent-side poll
  `GET /api/v1/ingest/{token}/agent/ack?session_id=` (token-gated, auth-free).
- IM 指令确认（`ok/approve/deny/done <会话ID>`）由 P8 receive 链路承载：指令经
  `receive.Sink` 调同一个 `Confirm` 状态机，回执经 outbox 发回同一通道；非指令
  消息落站内收件箱。会话 ID 必须是 ULID 形态才按指令处理。

## Bidirectional bots / receive ABI（P8）

- A receive-capable bot gets ONE dedicated WASM instance per channel
  (`bot/receive-<channelID>`), never returned to the send pool — long-poll
  cursors live in guest memory and must not interleave with sends.
- `receive.Manager` reconciles every minute: discovers enabled channels of
  receive-capable types (`channelApp.ListSnapshots`, system scope, decrypted
  config), starts loops, restarts on `updated_at` change, stops on
  disable/archive; per-channel failures never abort the sweep.
- **单实例约束**：receive manager 无跨实例互斥（光标在进程内存、无分布式锁）。
  多副本部署会为同一通道各开一条 loop → 同一消息被消费两次（重复回复/重复
  inbox 记录；指令 Confirm 有状态机幂等，无副作用）。outbox 有 claim CAS 多实例
  安全；**receive-capable 通道存在时部署必须单副本**（或用 k8s 单副本 Deployment）。
- Loop: `bot_receive` → deliver messages synchronously → next poll. Guest
  errors back off 1s→30s on the same instance; traps/call timeouts destroy and
  recreate the instance. Metrics: `octopus_bot_receive_total{bot,status}`,
  `octopus_bot_receive_messages_total`.
- Sink: `ok|approve <ULID>` / `deny <ULID> [reason]` / `done <ULID>` →
  agent confirm (operator = from_name), reply enqueued to the SAME channel via
  outbox. Anything else → inbox item (source = channel type). Empty content
  skipped; internal errors are never echoed to chat (generic failure reply).
  Authorization = chat membership: bind receive channels to private chats; any
  member can confirm sessions owned by the channel owner.
- Real receive bots (pure HTTP poll/long-poll in the guest): `telegram`
  (getUpdates, offset cursor, chat_id + human-only filter), `matrix` (/sync,
  initial sync only captures next_batch, filters the bot's own events,
  non-text msgtypes and other rooms), `mattermost` (channel posts `since`
  cursor, filters self/system posts, lazily cached display names),
  `weixin_claw` (iLink getupdates, 35s server hold, first batch only captures
  the cursor; stores the latest per-message `context_token` in host state KV
  keyed by bot_token+user so the pooled send instance can reply), `slack`
  (conversations.history poll, needs bot_token + history scopes; auth.test
  caches the bot user id; filters self/bot/subtyped/empty messages),
  `wecom_bot` AIBot (host WebSocket `wss://openws.work.weixin.qq.com`:
  aibot_subscribe handshake, 25s ping with 2-missed-pong reconnect, text
  callbacks only; stores ws handle + last callback req_id in state KV so the
  send pool replies with aibot_respond_msg on the same connection). Cursors
  live in the dedicated guest instance; on restart telegram may replay recent
  updates but matrix/mattermost/slack intentionally skip backlog. Telegram Bot
  API allows only ONE getUpdates consumer per bot token — create at most one
  telegram channel per token.
- Dual-mode bots declare `receive_required` keys (slack: bot_token+channel).
  StartReceive returns `ErrReceiveUnsupported` when the channel config lacks
  them; the manager remembers the config version so webhook-only channels are
  not retried every sweep.
- Receive budgets: default poll 40s (covers iLink's 35s hold), receive call
  timeout 50s, guest HTTP ceiling 60s; send calls remain bounded by the 30s
  send CallTimeout.
- `wecom_bot` supports both shapes: group-robot webhook outbound (text/
  markdown/image + JSON passthrough) and AIBot WebSocket bidirectional
  (bot_id+bot_secret; one octopus instance per AIBot — a second connection
  kicks the first via disconnected_event). `openclaw` remains send-only by
  design. Test-only reference implementation remains
  `internal/testkit/fixtures/longpoll`.

## Ingress（P1）

- ntfy JSON 发布体的 `actions`（http/view）渲染进正文 `🔔 Actions:` 行 +
  整段 JSON 透进 `vars.actions`（broadcast 等未知类型跳过）；header 形态的
  Actions 暂不解析（文档注明）。
- Robot dialects reuse their platforms' outbound payload shapes verbatim so
  existing tools point at octopus unchanged: `/api/v1/ingest-dingtalk|wecom|
  feishu/{token}` (text/markdown extracted, unknown msgType passed through as
  the message body).
- Sources: `prometheus` / `zeus` / `agent` parsers plus `generic` (any JSON
  object or plain text → unified Event, fingerprint = sha256(title,message,
  labels) so dedup windows work). Dialect wire formats translate at the
  transport layer and share the exact same pipeline via `HandleEvent`:
  `PUT|POST /api/v1/ingest-ntfy/{token}` (ntfy publish protocol: Title/
  Priority/Tags headers or JSON publish body; priority 5→critical, tags
  rotating_light/fire→critical) and `POST /api/v1/ingest-slack/{token}`
  (Incoming Webhook `{"text","username","channel"}`, blocks-only text
  extracted). `ev.Fingerprint` empty → app-level deterministic fallback.
- `POST /api/v1/ingest/{token}` is auth-free (token is the credential); keyed
  token-bucket rate limit (120/min, burst 20) returns 429 + Retry-After.
- Routing rules live as JSON on the ingest row: first matching rule wins, fall
  back to implicit default (targets + severity_filter + ignore_resolved).
- Ownership of referenced channels/templates is validated at save time;
  delivery runs as system identity.
- `alert_tickets` unique per (ingest_id, fingerprint); dedup suppression is an
  atomic counter; escalate worker re-sends `last_message` with a prefix, bounded
  by max_repeats.

## Data / delivery invariants

- `channels` + `channel_credentials`: secrets split by manifest
  `secret_fields`, encrypted with `pkg/secretx`; API always masks `******`.
- `send_jobs`: `pending -> processing -> succeeded/failed`; CAS claim; stale
  `processing` requeued; `(channel_id, idempotency_key)` unique.
- `send_attempts`: one row per attempt; excerpt capped 2048.
- Retry only network / 429 / 5xx; 4xx and bot business rejection terminal.
- `send_jobs.next_attempt_at` + retry policy; no in-process scheduler.

## WASM bot contract

Guest exports: `bot_manifest`, `bot_validate`, `bot_send`, `bot_alloc`,
`bot_free`; receive-capable bots additionally export `bot_receive`
(`capabilities.receive=true`, optional — old bots unaffected). Reactor
`_initialize` called by host. Host imports module `octopus`:
`http_request`, `http_response_len`, `http_response_read`,
`http_response_close`, `log`, `now_ms`, `state_get`/`state_set`
(process-local KV for bridging short-lived receive credentials to the send
pool; namespaced per bot, lost on restart), `ws_open`/`ws_read`/`ws_write`/
`ws_close` (host-side WebSocket for bidirectional bots; dialer re-validates
resolved IPs at connect time, connections are closed when their owning guest
instance is destroyed). Pointer/length is `(ptr<<32)|len`.

- `Serve(bot)` must be called from plugin `init()` (runs during `_initialize`);
  implementing the optional `Receiver` interface (`Receive(ctx, req)`) makes
  Serve wire `bot_receive` automatically.
- `bot_receive(ptr,size)` takes JSON `{"timeout_ms":N,"config":{...}}` and
  returns `{"messages":[...],"error":{...}}`; config is sent on every call so
  channel config updates take effect without a configure step.
- Host: compile once, instance pool (default 4), 512 memory pages, 30s call
  timeout, 8MiB response cap; timeout/crash destroys and refills the instance.
- Load is fail-fast: bad module, bad manifest, duplicate name -> startup error.
- Host HTTP only http/https; `allow_loopback` requires manifest
  `network: ["loopback"]`; private/link-local/unspecified always denied;
  redirects re-checked, max 3.
- Plugins are built-in/trusted; third-party plugins need allowlist +
  signature + manifest audit before opening.
- P6 batch added slack/discord/dingtalk_bot/kook/qq_official/line/matrix/
  mattermost/satori and P7 added wechat_mp/wechat_app/dingtalk_work/feishu_app
  plus email via the smtp_request/smtp_response_* host imports; P8 added
  weixin_claw + wecom_bot + lanxin (21 total; in-instance token cache with 300s early expiry; SMTP
  guard = checkHost with an explicit "private" capability for internal relays).
  P8 also added host WebSocket imports for the wecom AIBot connection.

## Media attachments（媒体附件）

- guest 内存默认 1024 pages（64MiB）：5MiB 附件出站的 guest 峰值 ≈ base64 尺寸
  ×3（ABI 拷入 + json 解析 + 拷出 ≈ 20MiB+），512（32MiB）实测 trap（e2e 钉住）；
  显式配置更低会覆盖默认，容器/本地/demo 配置已同步。
- `media_assets`（迁移 `20261212_11_media`）：字节整列入库（随行删除，无磁盘配置）；
  单附件 ≤5MiB——投递时 base64 进 `send_jobs.payload` 的 metadata，guest HTTP
  出站 8MiB 上限留余量；上传 multipart 字段 `file`。
- 消费链路：`sends`/`sends/quick` 的 `media_id` → `delivery.WithMediaResolver`
  → payload `metadata.media_base64/media_name/media_content_type` → bot Send 读取：
  telegram `sendPhoto`（手工 multipart）、钉钉/企微群机器人 `image`（base64+md5，
  md5=原始字节）、飞书应用（`im/v1/images?type=message` 素材上传 → `image_key`
  → img 消息 content 为 JSON 字符串）、slack（`files.getUploadURLExternal` 换
  upload_url+file_id → POST 字节 → `files.completeUploadExternal` 带 channel_id+
  initial_comment 分享；webhook-only 明确报错）、discord（`payload_json` 声明
  attachments + `files[0]` 文件 part，webhook 与 bot 端点同构）、
  generic webhook（body 附 `media:{filename,content_type,base64}` 透传给集成方，
  无附件时不带该字段保持兼容；HMAC 签名覆盖含 media 的完整 body）。
  无 webhook 的 AIBot 通道带媒体 → 400 明确报错。
- 下载安全：`Content-Disposition: attachment` + `nosniff`，html/svg 强制
  `application/octet-stream`（防存储型 XSS）；owner scope（admin 全量）。
- Hertz 请求体上限已提到 8MiB（`WithMaxRequestBodySize`）。

## Outbound callbacks（出站回调）

- `outbound_webhooks`（迁移 `20261212_10_callback`）：owner + url + 加密密钥
  （secretx，明文仅创建/轮换回显一次）+ on_success/on_failure/allow_loopback/enabled。
- 投递终态（delivery `WithTerminalHook`）→ `OnSendTerminal` 异步分发：
  best-effort，失败只记日志，绝不影响投递结果。
- 请求头：`X-Octopus-Event`（send.succeeded/send.failed/send.test）、
  `X-Octopus-Signature: sha256=HMAC-SHA256(body, secret)`、
  `X-Octopus-Delivery`（ULID，集成方幂等键）。
- 重试：5xx/网络 1s、3s 退避最多 3 次；**4xx 不重试**（集成方语义错误）。
- SSRF：复用 `wasm.OutboundClient`（连接层逐 IP 校验；回环/内网需
  `allow_loopback` 显式开启，与 webhook bot 同语义）。
- 管理面 `/api/v1/webhooks`（非 admin 仅本人，admin 全量）。

## Template market（模板市场）

- `templates.visibility` 列（迁移 `20261213_01_template_visibility`，存量行默认
  private 不自动公开）：`private` 仅本人 / `public` 发布到市场（同部署全员可导入）。
- 发布走既有 `PATCH /api/v1/templates/{id}` 带 `visibility`（非法值 400，归档模板
  不可变更）；列表 `GET /api/v1/templates?scope=market` 返回全员 public+enabled
  （含 content 与 owner_id，供预览/导入/显示发布者）。
- `POST /api/v1/templates/import` `{template_id}`：复制到调用者名下，重名自动加
  ` (2)`…` (10)` 序号；私有模板对非 owner 统一 404（不泄露存在性）。
- 前端 Templates 页：每行可见性徽标 + 发布/取消发布按钮；「浏览模板市场」卡片
  分页列出公共模板，行内导入/查看。

## Conventions

- oekit first; no bare `go func` (use `oekit/concurrency/async`).
- Constructor injection; no global service locators.
- New channel type = bot manifest + WASM plugin, not a core switch.
- Generated files / `kitex_gen` are never hand-edited.
- Secrets never committed; production key via `OCTOPUS_ENCRYPTION_KEY`.
## Repo

- Remote: github.com/yi-nology/octopus（公开仓，MIT；2026-12-11 由 octopus-v2 更名接管 `octopus` 名号，上一代归档为 octopus-v1）。
  官网 https://yi-nology.github.io/octopus/（docs/site + pages.yml workflow，含 Swagger UI /openapi.html）；可跑演示 demo/demo.sh。
- 2026-12-10: history was rewritten with git filter-repo to strip
  `plugins/bots/*.wasm` build artifacts (they had leaked into history via a
  mangled .gitignore line).
- gitleaks full-history scan: clean（开源前后各扫过一遍）。
- New module migrations MUST be registered in migrations/all.go in the same
  commit as the module — "no such table" in tests means you forgot.
