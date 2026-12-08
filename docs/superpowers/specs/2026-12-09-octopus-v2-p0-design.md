# octopus-v2 P0 Design — Foundation + Messaging Core

- Status: Draft for review
- Date: 2026-12-09
- Owner: MurphyYi
- Target repo: `/Users/zhangyi/my_project/octopus-v2`
- Module: `github.com/yi-nology/octopus-v2`
- Scope: P0（Foundation + Messaging Core）
- v1: `yi-nology/octopus` 保持运行，仅作为行为参考和回退；不共享代码、不迁移数据

---

## 1. Context and Goals

v1 是已上线的消息模板/通知平台，包含 24 类通道、告警路由、agent 会话、inbox、订阅、API Key、Kitex RPC 和 Vue 管理台。它的主要问题是：按技术层分包、`internal/service` 域边界弱、通道配置与敏感字段靠 switch 维护、bot 能力只能编译进主二进制。

本项目是 greenfield 重写，最终目标是与 v1 功能 parity，但按子项目分阶段交付。P0 只交付可运行的 **Foundation + Messaging Core**：

1. 可供后续 7 个子项目复用的目录、依赖注入、配置、DB、错误、观测和测试基座。
2. 一条真实的 `channel → template → send → outbox → bot plugin` 链路。
3. 一套 **WASM Bot 插件体系**：bot 从第一天就是插件，新增 bot 不改核心。
4. 4 个代表性 WASM bot：`webhook`、`feishu_bot`、`telegram`、`onebot`。

P0 成功标准：

- 新仓 `make run` 可启动，migrations 可执行，`/healthz`/`/readyz`/`/metrics` 正常。
- 通过 API 创建 channel、template，发起 send；outbox worker 把消息交给 WASM bot 插件。
- 4 个 `.wasm` 插件可加载，`/api/v1/bots` 返回 manifest，channel 配置由 manifest 校验。
- 失败可重试，attempt 落库；幂等键重复提交返回同一 job。
- `go test ./...`、`-race`、staticcheck、govulncheck、WASM 编译、Docker build 全绿。

---

## 2. Non-Goals（P0 明确不做）

- 告警/zeus/agent 入向接入与路由规则（P1）。
- Agent 会话、ack、IM 指令、提醒（P2）。
- Inbox、digest、订阅偏好（P3）。
- API Key / ext 使用面（P4）。
- Kitex RPC、Thrift/hz 生成（P4）。
- Vue 前端、登录 UI（P5）。
- 其余 20 个 bot 的插件化（P6）。
- bot 的 receive/stream/card/media 能力（P2+）。
- Nacos/NNS 服务发现与多环境配置（P1）。
- 限流、熔断、多副本 CAS 优化、热重载（P1）。
- v1 数据迁移、双写、灰度切换。

---

## 3. Architecture Principles

1. **Modular monolith + Vertical Slice**：每个业务模块自带 domain/app/port/adapter/transport。
2. **Hexagonal**：业务只依赖 port；DB、HTTP、WASM host、第三方 API 都是 adapter。
3. **显式依赖**：构造器注入；没有 `repository.Default`、包级可变单例、`init()` 业务注册。
4. **契约先行**：HTTP 由 OpenAPI 定义；bot 由 manifest + ABI 定义；DB 由版本化 migration 定义。
5. **Bot 即插件**：bot 不编译进主二进制；WASM 沙箱加载；manifest 是配置/密钥/能力唯一事实源。
6. **安全默认**：凭据只在 host 解密后按次传给插件；插件无 fs/env/socket；出站 HTTP 由 host 统一 SSRF 管控。
7. **可观测默认**：request_id、结构化日志、指标、trace、health 从第一天就有。
8. **YAGNI**：P0 不引入消息总线、CQRS、事件溯源、K8s operator。

---

## 4. Repository Layout

```
octopus-v2/
  cmd/
    octopusd/main.go              # 唯一服务进程
    octopus-migrate/main.go       # 独立迁移命令
  internal/
    platform/
      config/                     # strict config loader + env expansion
      logging/                    # oekit/logx
      database/                   # gormx open/pool/tx/migrate
      httpserver/                 # hertz server + middleware + health/metrics
      telemetry/                  # tracing + metrics
      auth/                       # X-Auth-* 网关身份
      lifecycle/                  # 启动/停机编排
    kernel/
      errors/                     # 错误码 + wrapping
      id/                         # ULID generator
      clock/                      # Clock port
      pagination/                 # 分页契约
      transaction/                # TxManager port
      result/                     # 响应包络
    testkit/                      # DB/clock/id/HTTP 测试夹具
    modules/
      channel/
        domain/                   # Channel/Credential/TypeSpec/status/errors
        app/                      # Create/Update/Archive/Get/List
        port/                     # Repository/Cipher/TypeRegistry
        adapter/
          mysql/                  # GORM 仓储
          secretx/                # 凭据加解密
        transport/http/           # handler + DTO
      template/
        domain/
        app/
        port/
        adapter/mysql/
        transport/http/
      delivery/
        domain/                   # SendJob/SendAttempt/RetryPolicy
        app/                      # EnqueueSend/ProcessJob/GetJob
        port/                     # JobRepo/AttemptRepo/Renderer/Notifier
        adapter/
          mysql/
          worker/                 # outbox worker
        transport/http/
  pkg/
    botplugin/                    # host 侧公开契约
    botplugin/wasm/               # wazero loader/ABI/host HTTP
    botplugin/testkit/            # 契约测试 + 测试插件
  sdk/
    go/botplugin/                 # 插件作者 SDK（Serve/HTTP/Log）
  bots/
    webhook/main.go
    feishu_bot/main.go
    telegram/main.go
    onebot/main.go
  plugins/bots/                   # 构建产物 *.wasm（运行时加载）
  api/openapi/octopus.v1.yaml
  migrations/                     # gormigrate migration 注册
  tests/                          # 跨模块集成/E2E
  deploy/
```

依赖规则：

- `platform` 只 import oekit 和 stdlib，不 import `internal/modules`。
- `kernel` 只 import stdlib 和 oekit 基础包。
- 模块之间只能 import 对方的 `port`；禁止跨模块 import `adapter`/`transport`。
- `pkg/botplugin` 不 import `internal/*`，保证外部插件可复用。
- 组合根只在 `cmd/octopusd/main.go`。

---

## 5. Module Responsibilities

### channel

- Channel 元数据、状态、配置校验、凭据加密。
- `TypeRegistry` 从 bot manifest 构建：type → manifest + secret fields + config schema。
- 不负责发送。

### template

- 模板内容、变量定义、Go Template 渲染、缺失变量校验。
- 不依赖 channel。

### delivery

- SendJob/SendAttempt 状态机。
- Enqueue、outbox claim、重试、终态。
- 通过 `Notifier` port 调用 bot；不直接 import channel/template 的 adapter。
- 通过 `Renderer` port 调用 template。

---

## 6. Naming Contract

| 层 | 规则 | 示例 |
|---|---|---|
| Domain entity | `NewX` 构造 + 行为方法 | `NewChannel`, `Channel.Enable`, `Channel.Archive`, `NewSendJob`, `Job.MarkProcessing`, `Job.Succeed`, `Job.Fail` |
| App use case | 动词 + 资源，不使用 `Service` 后缀 | `CreateChannel`, `UpdateChannel`, `ArchiveChannel`, `GetChannel`, `ListChannels`, `CreateTemplate`, `EnqueueSend`, `ProcessJob` |
| Repository port | CRUD + 状态迁移 | `Create`, `Update`, `GetByPublicID`, `List`, `Archive`, `ClaimNext`, `MarkSucceeded`, `MarkFailed`, `ScheduleRetry` |
| Outbound port | 能力名 | `Notifier.Send`, `Renderer.Render`, `CredentialCipher.Encrypt/Decrypt`, `BotValidator.Validate` |
| HTTP handler | 未导出，只做 bind → app → response | `createChannel`, `sendMessage` |
| Error | 领域哨兵 + code | `channel.ErrNotFound`, `delivery.ErrChannelDisabled`, `kernel/errors.Code` |

禁止：`XxxService`、`Dispatch`/`Execute` 这类跨层含糊命名、全局 registry 单例。

---

## 7. oekit Mapping

| 能力 | oekit 模块 | 使用点 |
|---|---|---|
| 配置 | `core/config` | strict YAML + `${ENV}` 展开 + 未知键拒载 |
| 生命周期 | `core/lifecycle` | 启动/停机阶段 |
| 日志 | `logx` | 结构化日志、request_id、uid |
| DB | `gormx` | 开库、连接池、事务 |
| HTTP server | `hertz` + `middleware` | 路由、恢复、访问日志、请求 ID |
| 健康 | `hertz/health` | `/healthz`、`/readyz` |
| 指标 | `metrics` | Prometheus |
| Trace | `tracing` | OTel |
| 并发 | `concurrency/async` | outbox worker 监督循环 |
| 重试 | `concurrency/retry` | 退避 |
| HTTP 出站 | `pkg/httpjson` | WASM host HTTP、bot 出站 |
| 加密 | `pkg/secretx` | 凭据 AES + key ring |
| 错误 | `pkg/errors` | 包装/堆栈 |
| ID | `kitx/uidgen` | worker id 等非公开 ID |

P1 再引入 `ratelimit`、`breaker`、`redisx`、`registry/nacos`、`nns`、`kitex`。

WASM runtime 使用 `github.com/tetratelabs/wazero v1.12.0`（非 oekit），隔离在 `pkg/botplugin/wasm`。

---

## 8. Bot Plugin System (WASM)

### 8.1 Feasibility（已验证）

- Go 1.26.12
- `GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared`
- `//go:wasmexport` 导出函数，`//go:wasmimport` 导入 host 函数
- wazero v1.12.0 可实例化 WASI reactor、调用 `_initialize` 与导出函数
- 单插件约 1.8MB，无 cgo

### 8.2 Manifest

每个 `.wasm` 导出 `bot_manifest()`，返回 JSON：

```json
{
  "api_version": "botplugin/v1",
  "abi_version": 1,
  "name": "onebot",
  "display_name": "OneBot v11（QQ）",
  "version": "1.0.0",
  "description": "OneBot v11 HTTP API",
  "capabilities": {
    "send": true,
    "receive": false,
    "stream": false,
    "card": false,
    "media": false,
    "network": ["public", "loopback"]
  },
  "config": [
    {"key": "api_base", "label": "OneBot API 地址", "type": "string", "required": true},
    {"key": "access_token", "label": "Access Token", "type": "password", "required": false},
    {"key": "target_type", "label": "目标类型", "type": "select", "options": ["group", "private"], "default": "group"},
    {"key": "target_id", "label": "目标 ID", "type": "string", "required": true}
  ],
  "secret_fields": ["access_token"]
}
```

规则：

- `api_version` 必须为 `botplugin/v1`；`abi_version` 必须为 `1`。
- `name` 唯一，作为 `channels.type`。
- `config` 是前端动态表单与服务端校验的唯一来源；字段类型：`string/password/number/boolean/select/json`。
- `secret_fields` 必须是 `config` 的子集；host 只加密这些字段，且只按次传给插件。
- `capabilities.network`：`public`（公网 HTTP）、`loopback`（仅本机回环）。
- P0 只支持 `send`；`receive/stream/card/media` 为 false，后续版本扩展 ABI。

### 8.3 ABI v1

**Guest exports**

| 导出 | 签名 | 语义 |
|---|---|---|
| `_initialize` | `() -> ()` | Go reactor 初始化，host 调用一次 |
| `bot_manifest` | `() -> uint64` | 返回 `(ptr<<32 \| len)`，指向 UTF-8 JSON |
| `bot_validate` | `(ptr,len uint32) -> uint64` | 返回 `(ptr<<32 \| len)`，JSON `{ok:true}` 或 `{error:{code,message}}` |
| `bot_send` | `(ptr,len uint32) -> uint64` | 返回 `(ptr<<32 \| len)`，JSON SendResponse |
| `bot_alloc` | `(size uint32) -> uint32` | 分配 guest 内存 |
| `bot_free` | `(ptr,size uint32) -> ()` | 释放 guest 内存 |

**Host imports（module `octopus`）**

| import | 签名 | 语义 |
|---|---|---|
| `http_request` | `(reqPtr,reqLen uint32) -> int32` | 执行 HTTP，返回 handle（>=0）或负错误码 |
| `http_response_len` | `(handle int32) -> uint32` | 响应 JSON 长度 |
| `http_response_read` | `(handle,ptr,cap uint32) -> uint32` | 读取响应，返回实际字节数 |
| `http_response_close` | `(handle int32) -> ()` | 释放 host 侧响应 |
| `log` | `(level,ptr,len uint32) -> ()` | 结构化日志 |
| `now_ms` | `() -> int64` | UTC 毫秒 |

错误码：`-1` 参数非法，`-2` 网络错误，`-3` SSRF 拒绝，`-4` 超时，`-5` 响应超限。

**SendRequest JSON**

```json
{
  "channel": {"public_id": "01J...", "type": "onebot"},
  "config": {"api_base": "http://127.0.0.1:3000", "access_token": "...", "target_type": "group", "target_id": "123"},
  "message": {"content": "hello", "format": "text", "metadata": {}}
}
```

**SendResponse JSON**

```json
{"status_code": 200, "body": "...", "retry_after_ms": 0, "error": null}
```

失败：

```json
{"status_code": 500, "body": "...", "retry_after_ms": 0, "error": {"code": "upstream_error", "message": "..."}}
```

**Host HTTP Request/Response JSON**

```json
{"method":"POST","url":"https://example.com/hook","headers":{"Content-Type":"application/json"},"body_base64":"...","timeout_ms":30000,"allow_loopback":false}
```

```json
{"status":200,"headers":{"Content-Type":"application/json"},"body_base64":"...","error":null}
```

Host 规则：

- 只允许 `http/https`。
- `allow_loopback=true` 仅在 manifest `network` 包含 `loopback` 时允许；否则返回 `-3`。
- 响应体上限 8MiB；超限返回 `-5`。
- 请求/调用超时 30s；超时返回 `-4`。
- 不自动重试；重试语义在 delivery 层。

### 8.4 Host Runtime & Sandbox

- wazero Runtime 单例；每插件 `CompiledModule` 单例；实例池默认 4。
- WASI：不挂 preopen、stdin/stdout/stderr、环境变量；`_initialize` 后调用导出函数。
- 内存上限：512 pages（32MiB）。
- `WithCloseOnContextDone(true)` + 每次调用 context timeout；超时/崩溃销毁实例并从池中剔除。
- 插件目录：`plugins.dir`（默认 `./plugins/bots`）。
- 启动加载：扫描 `*.wasm`，编译、实例化、`_initialize`、读 manifest、校验 API/ABI；失败 fail-fast。
- 热重载：P1；P0 启动加载。
- 实例池：`sync.Pool` 或 buffered channel；获取超时返回错误；调用结束归还。
- 编译缓存：内存 `CompilationCache`；磁盘缓存 P1。

### 8.5 Plugin Trust & Security

- P0 只加载内置 4 个插件；目录由部署方控制。
- 外部第三方插件后续版本再开放：需要 allowlist + SHA256 校验 + manifest 能力审计。
- 插件拿不到 fs/env/socket；所有出站必须经 `http_request` host 函数。
- 凭据按次传入；插件声明的 `secret_fields` 之外不传。
- 恶意插件仍可能把拿到的凭据通过允许的公网 HTTP 外传；因此第三方插件必须显式信任/签名，内置插件随发布物审计。
- `loopback` 能力默认不给第三方插件；只给 OneBot/Satori/Matrix 等本地协议端。

### 8.6 Plugin SDK

`sdk/go/botplugin`：

```go
type Bot interface {
    Manifest() Manifest
    Validate(config map[string]any) error
    Send(ctx context.Context, req SendRequest) (SendResponse, error)
}

func Serve(bot Bot) // 导出 ABI，进入 reactor
```

- SDK 提供 `HTTPClient`（host import）、`Log`、`Now`、JSON helper。
- 插件不直接使用 `net/http`；测试时 SDK 支持注入 fake HTTP client（native build tag）。
- 构建：`GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugins/bots/<name>.wasm ./bots/<name>`。

### 8.7 P0 Bots

| Bot | Config | Capabilities | 说明 |
|---|---|---|---|
| `webhook` | `url`, `headers`(json), `secret`(password) | public | POST JSON `{content,format}`；可选 HMAC-SHA256 |
| `feishu_bot` | `webhook_url`, `sign_secret`(password) | public | 飞书群机器人 text，支持加签 |
| `telegram` | `bot_token`(password), `chat_id` | public | `sendMessage` |
| `onebot` | `api_base`, `access_token`(password), `target_type`, `target_id` | public, loopback | `send_group_msg` / `send_private_msg` |

### 8.8 More Bots Roadmap

| 阶段 | Bot | 说明 |
|---|---|---|
| Bot batch 1（可与 P1 并行） | `wechatpad` | WeChatPadPro 个人微信 HTTP API |
| Bot batch 1（可与 P1 并行） | `wecomcs` | 企业微信客服回调 + 客服消息 |
| Bot batch 1（可与 P1 并行） | `lark_app` | Lark 国际版应用（Feishu SDK 换 base URL） |
| Bot batch 2（P2 后） | `http_bot` / `websocket` / `webpage` | 入向 Bot 模式，需要 receive ABI |
| P6 | 其余 20 个 v1 通道 | 全部迁成 WASM 插件 |

Receive ABI（后续批次）：host 调用 guest `bot_receive` 或 guest 长驻注册 handler；涉及长连接/回调、实例生命周期、去重、限流，P0 不实现。

---

## 9. Data Model

### 9.1 Conventions

- 表名：snake_case 复数。
- 主键：`id BIGINT UNSIGNED AUTO_INCREMENT`。
- 外部 ID：`public_id CHAR(26) ascii_bin`，ULID。
- 归属：`owner_id VARCHAR(64)`，来自 `X-Auth-User-Id`。
- 时间：`DATETIME(3)`，UTC 存储，展示层本地化。
- 状态：`VARCHAR(16/32)`，应用层校验；不使用数据库 enum。
- 软删：不使用 `deleted_at`；用 `status='archived'`；名称唯一。
- JSON：MySQL `JSON`；SQLite `TEXT`（GORM 映射）。
- 迁移：`gormigrate/v2` 版本化 Go migration，MySQL/SQLite 同一套。

### 9.2 Tables

#### channels

| 列 | 类型 | 约束 |
|---|---|---|
| id | BIGINT UNSIGNED | PK AUTO_INCREMENT |
| public_id | CHAR(26) | NOT NULL, UNIQUE |
| owner_id | VARCHAR(64) | NOT NULL |
| name | VARCHAR(128) | NOT NULL |
| type | VARCHAR(32) | NOT NULL |
| status | VARCHAR(16) | NOT NULL DEFAULT 'enabled' |
| config_json | JSON | NOT NULL |
| created_at | DATETIME(3) | NOT NULL |
| updated_at | DATETIME(3) | NOT NULL |

索引/约束：

- `UNIQUE (owner_id, name)`
- `INDEX (owner_id, type, status)`
- `INDEX (created_at)`
- 逻辑外键：`type` 必须存在于 BotRegistry；不建 DB enum。

#### channel_credentials

| 列 | 类型 | 约束 |
|---|---|---|
| channel_id | BIGINT UNSIGNED | PK, FK channels(id) ON DELETE CASCADE |
| ciphertext | MEDIUMBLOB | NOT NULL |
| key_version | VARCHAR(32) | NOT NULL |
| updated_at | DATETIME(3) | NOT NULL |

#### templates

| 列 | 类型 | 约束 |
|---|---|---|
| id | BIGINT UNSIGNED | PK |
| public_id | CHAR(26) | NOT NULL, UNIQUE |
| owner_id | VARCHAR(64) | NOT NULL |
| name | VARCHAR(128) | NOT NULL |
| description | VARCHAR(512) | NOT NULL DEFAULT '' |
| content | MEDIUMTEXT | NOT NULL |
| variables_json | JSON | NOT NULL |
| status | VARCHAR(16) | NOT NULL DEFAULT 'enabled' |
| version | INT | NOT NULL DEFAULT 1 |
| created_at | DATETIME(3) | NOT NULL |
| updated_at | DATETIME(3) | NOT NULL |

索引/约束：

- `UNIQUE (owner_id, name)`
- `INDEX (owner_id, status)`

#### send_jobs

| 列 | 类型 | 约束 |
|---|---|---|
| id | BIGINT UNSIGNED | PK |
| public_id | CHAR(26) | NOT NULL, UNIQUE |
| owner_id | VARCHAR(64) | NOT NULL |
| channel_id | BIGINT UNSIGNED | NOT NULL, FK channels(id) |
| template_id | BIGINT UNSIGNED | NULL, FK templates(id) |
| status | VARCHAR(16) | NOT NULL DEFAULT 'pending' |
| idempotency_key | VARCHAR(128) | NULL |
| payload_json | JSON | NOT NULL |
| attempt_count | INT | NOT NULL DEFAULT 0 |
| max_attempts | INT | NOT NULL DEFAULT 5 |
| next_attempt_at | DATETIME(3) | NOT NULL |
| last_error_code | VARCHAR(64) | NOT NULL DEFAULT '' |
| last_error_message | TEXT | NULL |
| started_at | DATETIME(3) | NULL |
| finished_at | DATETIME(3) | NULL |
| created_at | DATETIME(3) | NOT NULL |
| updated_at | DATETIME(3) | NOT NULL |

状态：`pending`、`processing`、`succeeded`、`failed`、`canceled`。

索引/约束：

- `UNIQUE (channel_id, idempotency_key)`
- `INDEX (status, next_attempt_at)`
- `INDEX (owner_id, created_at)`
- `INDEX (channel_id, created_at)`
- `INDEX (template_id)`

#### send_attempts

| 列 | 类型 | 约束 |
|---|---|---|
| id | BIGINT UNSIGNED | PK |
| job_id | BIGINT UNSIGNED | NOT NULL, FK send_jobs(id) ON DELETE CASCADE |
| attempt_no | INT | NOT NULL |
| status | VARCHAR(16) | NOT NULL |
| http_status | INT | NULL |
| duration_ms | INT | NOT NULL DEFAULT 0 |
| response_excerpt | VARCHAR(2048) | NOT NULL DEFAULT '' |
| error_code | VARCHAR(64) | NOT NULL DEFAULT '' |
| error_message | TEXT | NULL |
| started_at | DATETIME(3) | NOT NULL |
| finished_at | DATETIME(3) | NULL |

索引/约束：

- `UNIQUE (job_id, attempt_no)`
- `INDEX (job_id, started_at)`

`send_attempts.status`：`success`、`failed`。

### 9.3 Credential Encryption

- `TypeRegistry` 从 manifest 读取 `secret_fields`。
- 创建/更新 channel 时，把 config 拆成 `public` 与 `secret`。
- `secret` 序列化为 JSON，用 `pkg/secretx` 加密，写 `channel_credentials.ciphertext`；`key_version` 记录主钥版本。
- 读取时按 `key_version` 解密；失败返回 `credential_decrypt_failed`，不静默降级。
- API 响应中 secret 字段用 `"******"` 掩码；更新时掩码值表示保留原值。
- 主钥轮换：`encryption_key` + `encryption_old_keys`（最多 8 把）；保存 channel 即重封。

### 9.4 Migrations

- `gormigrate/v2`，migration 函数只做 schema 变更，不写业务数据。
- `cmd/octopus-migrate` 是唯一迁移入口；`octopusd` 启动不自动迁移。
- 测试使用同一 migration，SQLite 内存/临时文件。
- 每个 migration 有稳定 ID；禁止修改已发布 migration。

---

## 10. API Contract

### 10.1 Envelope, Errors, Auth, Pagination

成功：

```json
{"data": {...}, "error": null, "request_id": "01J..."}
```

失败：

```json
{"data": null, "error": {"code": "channel_not_found", "message": "channel not found", "details": {}}, "request_id": "01J..."}
```

- HTTP 状态与错误码映射：`invalid_argument=400`、`unauthenticated=401`、`permission_denied=403`、`not_found=404`、`conflict=409`、`rate_limited=429`、`internal=500`。
- 错误码常量：`invalid_argument`、`unauthenticated`、`permission_denied`、`not_found`、`conflict`、`internal`、`channel_not_found`、`channel_name_conflict`、`channel_type_unknown`、`channel_config_invalid`、`credential_decrypt_failed`、`template_not_found`、`template_name_conflict`、`template_render_failed`、`send_job_not_found`、`channel_disabled`、`idempotency_conflict`。
- 认证：信任网关注入的 `X-Auth-User-Id`（必填）、`X-Auth-Username`、`X-Auth-Role-Ids`；本地开发 `auth.dev_user_id` 注入固定用户。无本地 users 表。
- `owner_id` 从 `X-Auth-User-Id` 读取；非 admin 只能访问自己的资源；admin 由 `auth.admin_role_ids` 判定。
- 分页：`page`（默认 1）、`page_size`（默认 20，最大 200）；响应 `{"items":[],"pagination":{"page":1,"page_size":20,"total":0}}`。

### 10.2 Endpoints（P0）

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/v1/bots` | 返回已加载 bot manifest 列表 |
| POST | `/api/v1/channels` | 创建通道 |
| GET | `/api/v1/channels` | 列表（type/status/page/page_size） |
| GET | `/api/v1/channels/{id}` | 详情（secret 掩码） |
| PATCH | `/api/v1/channels/{id}` | 更新（掩码保留） |
| DELETE | `/api/v1/channels/{id}` | 归档（status=archived） |
| POST | `/api/v1/channels/{id}/test` | 用 manifest 校验配置 + 插件 `bot_validate`，不发送消息 |
| POST | `/api/v1/templates` | 创建模板 |
| GET | `/api/v1/templates` | 列表 |
| GET | `/api/v1/templates/{id}` | 详情 |
| PATCH | `/api/v1/templates/{id}` | 更新 |
| DELETE | `/api/v1/templates/{id}` | 归档 |
| POST | `/api/v1/sends` | 入队发送，202 |
| GET | `/api/v1/sends/{id}` | job + attempts |
| GET | `/healthz` | 存活 |
| GET | `/readyz` | 就绪（DB + bot registry） |
| GET | `/metrics` | Prometheus |

所有路径参数 `{id}` 均为 `public_id`（ULID），不是内部 `BIGINT`。

### 10.3 Request/Response Examples

创建通道：

```json
POST /api/v1/channels
{
  "name": "ops-feishu",
  "type": "feishu_bot",
  "config": {
    "webhook_url": "https://open.feishu.cn/open-apis/bot/v2/hook/<webhook-id>",
    "sign_secret": "<sign-secret>"
  }
}
```

响应：

```json
{
  "data": {
    "id": "01J...",
    "name": "ops-feishu",
    "type": "feishu_bot",
    "status": "enabled",
    "config": {"webhook_url": "...", "sign_secret": "******"},
    "created_at": "2026-12-09T05:00:00Z",
    "updated_at": "2026-12-09T05:00:00Z"
  },
  "error": null,
  "request_id": "01J..."
}
```

创建模板：

```json
POST /api/v1/templates
{
  "name": "deploy-notice",
  "description": "部署通知",
  "content": "# {{.title}}\n{{.content}}",
  "variables": ["title", "content"]
}
```

发起发送：

```json
POST /api/v1/sends
{
  "channel_id": "01J...",
  "template_id": "01J...",
  "variables": {"title": "发布", "content": "v2.0.0 已上线"},
  "idempotency_key": "deploy-20261209-001"
}
```

响应 `202`：

```json
{"data":{"id":"01J...","status":"pending","attempt_count":0},"error":null,"request_id":"01J..."}
```

查询发送：

```json
{
  "data": {
    "id": "01J...",
    "status": "failed",
    "attempt_count": 1,
    "last_error_code": "upstream_error",
    "attempts": [
      {"attempt_no":1,"status":"failed","http_status":500,"duration_ms":120,"error_code":"upstream_error","response_excerpt":"..."}
    ]
  },
  "error": null,
  "request_id": "01J..."
}
```

---

## 11. Core Flows

### 11.1 Create/Update Channel

1. Auth middleware 读取 `owner_id`。
2. App 从 `TypeRegistry` 取 manifest；不存在 → `channel_type_unknown`。
3. Host 校验 manifest：必填、类型、select 选项；插件 `bot_validate` 做语义校验。
4. 拆分 `config` → `public` + `secret`；secret 用 `CredentialCipher` 加密。
5. 事务写 `channels` + `channel_credentials`。
6. 唯一键冲突 → `channel_name_conflict`。
7. 返回掩码后的 DTO。

### 11.2 Enqueue Send

1. 校验 `channel_id`/`template_id`/`variables`；channel owner scope。
2. 读取 channel + template；channel 必须 `enabled`。
3. `Renderer.Render` 渲染模板；缺失变量 → `template_render_failed`。
4. 生成 job：`status=pending`、`payload_json={content,format,metadata}`、`max_attempts=5`、`next_attempt_at=now`。
5. 幂等：`UNIQUE(channel_id,idempotency_key)`；冲突时返回已有 job（HTTP 202，响应体带原 job）。
6. 返回 202。

### 11.3 Outbox Worker

- `async.Supervise` 每 1s tick。
- `ClaimNext(batch=20)`：CAS 把 pending → processing；设置 `started_at`；只取 `next_attempt_at<=now`。
- 逐 job 调用 `ProcessJob`：
  1. 读 channel + decrypt credentials。
  2. `Notifier.Send(channel, message)`（WASM host）。
  3. 写 `send_attempts`。
  4. 成功 → `succeeded`；失败 → 可重试则 `ScheduleRetry`（指数退避 + jitter，最多 5 次），否则 `failed`。
- stale processing（`started_at < now-5m`）放回 pending。
- worker panic 单行隔离；`async.Supervise` 兜底。

### 11.4 Retry/Idempotency

- 可重试：网络错误、超时、HTTP 429/5xx、WASM `upstream_error`。
- 不可重试：4xx 配置/权限错误、`invalid_argument`、`channel_disabled`。
- 退避：`base=1s`，`factor=2`，`jitter=±20%`，`max=5m`；HTTP `Retry-After` 优先。
- 幂等：同 `(channel_id, idempotency_key)` 返回已有 job，不重复投递。

---

## 12. Observability

- Logs：`logx` JSON；字段 `request_id`、`trace_id`、`owner_id`、`channel_id`、`job_id`、`bot`。
- Metrics：
  - `octopus_http_requests_total{route,method,status}`
  - `octopus_send_jobs_enqueued_total{bot}`
  - `octopus_send_jobs_succeeded_total{bot}`
  - `octopus_send_jobs_failed_total{bot,reason}`
  - `octopus_send_attempt_duration_seconds{bot}`
  - `octopus_outbox_pending`
  - `octopus_bot_plugin_calls_total{bot,status}`
  - `octopus_bot_plugin_duration_seconds{bot}`
- Trace：HTTP → app → worker → host HTTP 的 span；WASM 调用记 `bot` 属性。
- Health：`/healthz` 零依赖；`/readyz` 检查 DB + 至少一个 bot manifest 加载。

---

## 13. Testing Strategy

| 层 | 方式 |
|---|---|
| domain | 纯单测：状态机、校验、错误 |
| app | fake ports：repo/cipher/renderer/notifier |
| repository | SQLite + 同一 migration；事务/唯一键/claim |
| HTTP | `httptest` + 真实 handler + fake app/ports |
| bot ABI | Go WASI 测试插件；wazero 加载、manifest/validate/send |
| bot 逻辑 | SDK native 测试 + fake HTTP client |
| 端到端 | 创建 channel/template → send → fake webhook server → attempt 落库 |
| 质量门禁 | `go vet`、staticcheck、govulncheck、`go test -race`、WASM build |

测试 fixture 单源：`pkg/botplugin/testkit`、`internal/testkit`（DB/clock/id）。

---

## 14. CI / Build / Deploy

Make targets：

```bash
make bootstrap      # go mod download + frontend none
make run            # 本地 sqlite + 4 wasm 插件
make test           # go test ./...
make test-race
make lint           # vet + staticcheck + govulncheck
make bots           # 编译 4 个 wasm 插件
make docker         # 多阶段构建
make migrate        # 执行 migration
```

CI jobs：

1. `test`：Go vet + test -race。
2. `lint`：staticcheck + govulncheck。
3. `wasm`：`make bots` + 契约测试。
4. `docker`：构建镜像（含 plugins/bots）。
5. `secrets`：gitleaks。

Docker：

- builder：Go 1.26 + `make bots`。
- runtime：alpine，非 root uid 10001，包含 `octopusd`、`migrate`、`plugins/bots/*.wasm`。
- 配置通过挂载 YAML / 环境变量；生产由后续 P4 接入 Nacos。

---

## 15. P0 Delivery Slices

| Slice | 内容 | 验收 |
|---|---|---|
| S1 | repo skeleton、module、Makefile、config、CI | `make build` + CI 骨架 |
| S2 | kernel（errors/id/clock/pagination/tx） | 单测 |
| S3 | platform（config/db/migrate/http/health/metrics/auth） | `/healthz` |
| S4 | channel 模块 + manifest registry + mysql + secretx | CRUD + 掩码 + 唯一键 |
| S5 | template 模块 + renderer | CRUD + 渲染/缺变量 |
| S6 | delivery 模块 + outbox worker | 发送 + 重试 + attempt |
| S7 | botplugin host + SDK + ABI testkit | 测试插件加载/调用 |
| S8 | 4 个 WASM bots | 每个 bot 的 mock HTTP 测试 |
| S9 | HTTP API + OpenAPI + integration | 端到端 + `/api/v1/bots` |
| S10 | Docker + docs + final verification | CI 全绿 + README/ARCHITECTURE |

---

## 16. Parity Roadmap

- P1 Ingress & Routing：prometheus/zeus/agent 接入、规则、去重、静默、升级、工单。
- P2 Agent Collaboration：session、ack、IM 指令、提醒。
- P3 Inbox & Subscribers：inbox、digest、订阅偏好。
- P4 Integration Surface：API Key/ext、Kitex RPC、Thrift IDL（HTTP OpenAPI 已在 P0 建立）。
- P5 Frontend：Vue 3 管理台，按页面分批。
- P6 Adapter Parity：其余 20 个 v1 bot 迁为 WASM 插件；新增 bot 按 Bot batch 1/2 先行。
- P7 Parity Hardening：全量 E2E、性能、安全、发布。

每个子项目独立 spec → plan → implementation；P0 的 port/ABI 不得为后续子项目留下不可扩展的硬编码。

---

## 17. Risks & Decisions

| 风险 | 决策 |
|---|---|
| WASM Go 启动/内存开销 | 每插件实例池（默认 4）、编译缓存、512 pages；低吞吐通知场景可接受 |
| ABI 演进 | `botplugin/v1` + `abi_version=1`；破坏性变更升 v2，host 同时支持旧版 |
| 插件信任 | P0 仅内置 4 个；第三方插件后续版本加 allowlist/SHA256/能力审计 |
| 凭据泄露 | 仅按次传 secret_fields；插件无 fs/env/socket；公网 HTTP 仍可能外传，靠签名/信任解决 |
| MySQL/SQLite 差异 | 同一 GORM/migration；SQL 方言只在 mysql adapter；CI 双跑 |
| 全量 parity 范围大 | 已拆 P0–P7；P0 只交付核心链路 |
| 无数据迁移 | 新产品线；v1 继续运行；不承诺数据兼容 |
| Go reactor 行为 | 已验证 `-buildmode=c-shared` + `_initialize` + wazero v1.12.0 |
| 热重载 | P0 启动加载；P1 再做 |
| 多副本 outbox | P0 CAS claim；stale 回收；P1 可加 `FOR UPDATE SKIP LOCKED` |

已明确不做：Go 原生 `plugin`、编译期 bot 注册、P0 入向 receive、P0 前端、P0 RPC。

---

## 18. Acceptance Criteria

1. `make migrate && make run` 本地启动成功；`/healthz`/`/readyz` 200。
2. `/api/v1/bots` 返回 4 个 manifest；`channels.type` 只能取 manifest 中的 name。
3. 创建 `webhook` channel + template，`POST /sends` 后 fake webhook 收到消息；`send_jobs` 成功、`send_attempts` 有记录。
4. 上游返回 500 时 job 进入重试；第 5 次失败后终态 failed；`Retry-After` 被采纳。
5. 同 idempotency_key 重复提交不重复投递。
6. 4 个 WASM 插件均可加载；坏插件启动 fail-fast。
7. `go test ./...`、`-race`、staticcheck、govulncheck、WASM build、Docker build、gitleaks 全绿。
8. README + ARCHITECTURE + OpenAPI 完整；无 v1 代码 import、无 v1 数据库依赖。

---

## Appendix A — P0 config example

```yaml
server:
  addr: ":8080"
  read_timeout: 30s
  write_timeout: 30s
database:
  driver: mysql
  dsn: "${OCTOPUS_DB_DSN}"
  max_open_conns: 50
  max_idle_conns: 10
auth:
  dev_user_id: "dev-user"
  admin_role_ids: ["1"]
encryption:
  key: "${OCTOPUS_ENCRYPTION_KEY}"
  old_keys: []
bots:
  dir: "./plugins/bots"
  max_instances: 4
  memory_pages: 512
  call_timeout: 30s
outbox:
  interval: 1s
  batch_size: 20
  max_attempts: 5
  stale_after: 5m
telemetry:
  metrics_addr: ":9090"
  tracing_enabled: false
```

## Appendix B — P0 bot config keys

| bot | keys |
|---|---|
| webhook | `url`(required), `headers`(json), `secret`(password) |
| feishu_bot | `webhook_url`(required), `sign_secret`(password) |
| telegram | `bot_token`(password, required), `chat_id`(required) |
| onebot | `api_base`(required), `access_token`(password), `target_type`(group/private), `target_id`(required) |

## Appendix C — P0 bot manifest capabilities

- webhook: `send=true`, `network=["public"]`
- feishu_bot: `send=true`, `network=["public"]`
- telegram: `send=true`, `network=["public"]`
- onebot: `send=true`, `network=["public","loopback"]`

## Appendix D — P0 out of scope table

| 能力 | 阶段 |
|---|---|
| alert ingest/routing | P1 |
| agent session/ack | P2 |
| inbox/digest/subscriber | P3 |
| API key/ext/RPC | P4 |
| frontend | P5 |
| remaining 20 bots + new bots | P6 |
| E2E/perf/release | P7 |
```