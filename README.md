# octopus-v2

消息模板 + 发送编排平台的重构版本。P0 的公开契约是 **HTTP `/api/v1`** 与 **WASM bot 插件 manifest/ABI**；服务间调用走 Kitex RPC（后续批次）。

## 当前状态

- **Plan 1（已落地）**：config / SQLite+MySQL / HTTP 包络 / X-Auth-* 身份 / channel / template / delivery outbox / OpenAPI / E2E。
- **Plan 2（进行中）**：WASM bot runtime（wazero）+ Go SDK + `webhook` / `feishu_bot` / `telegram` / `onebot` 四个插件。落地后 `internal/modules/channel/adapter/catalog` 的静态 catalog 与 `delivery/adapter/notifier` 的 noop 会被替换。

## 5 分钟跑通（本地，SQLite）

```bash
make migrate      # 建表（octopus-migrate 是唯一迁移入口）
make run          # :8080
```

```bash
curl -s localhost:8080/api/v1/bots
```

本地 `etc/config-local.yaml` 配了 `auth.dev_user_id: "dev-user"`，不带 `X-Auth-*` 头时按该用户调试；生产必须由 zeus 网关注入 `X-Auth-User-Id`，未注入返回 401。

## API

- 统一响应包络 `{"data":...,"error":...,"request_id":"..."}`。
- 资源 id 均为 ULID（`public_id`），路径参数不是数据库主键。
- 契约见 [`api/openapi/octopus.v1.yaml`](api/openapi/octopus.v1.yaml)。

主要端点：

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/v1/bots` | 已加载 bot manifest |
| POST/GET | `/api/v1/channels` | 建通道 / 列表 |
| GET/PATCH/DELETE | `/api/v1/channels/{id}` | 详情（secret 掩码）/ 更新 / 归档 |
| POST | `/api/v1/channels/{id}/test` | manifest + 插件 `bot_validate` |
| POST/GET | `/api/v1/templates` | 建模板 / 列表 |
| GET/PATCH/DELETE | `/api/v1/templates/{id}` | 详情 / 更新 / 归档 |
| POST | `/api/v1/sends` | 入队发送，202 |
| GET | `/api/v1/sends/{id}` | job + attempts |
| GET | `/healthz`、`/readyz`、`/metrics` | 存活 / 就绪 / Prometheus |

## 发送链路

```
POST /api/v1/sends
  → channel snapshot（公开配置 + 解密 secret）
  → template render（Go template，missing key 失败）
  → send_jobs pending
  → outbox worker CAS claim → notifier（Plan 2: WASM bot）→ send_attempts
  → succeeded / failed / retry
```

- 幂等：`(channel_id, idempotency_key)` 唯一；同键重放返回已有 job。
- 重试：网络错误 / 429 / 5xx 可重试；4xx 与插件业务拒绝终态失败。
- 时间：`send_jobs.next_attempt_at` + 退避；stale `processing` 行自动放回 pending。

## 开发

```bash
make test
make test-race
make lint
```

## 安全

- 通道敏感字段按 bot manifest 的 `secret_fields` 拆分，`secretx` 加密存储；API 只回 `******`。
- 生产必须配 `OCTOPUS_ENCRYPTION_KEY`；未配时启动失败（fail-fast）。
- `/metrics`、`/healthz`、`/readyz` 不要求身份；其余 `/api/v1/*` 依赖网关注入的身份。
- 日志/issue/PR 中不要粘贴真实通道凭证。