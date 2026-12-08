# octopus-v2

消息模板 + 发送编排平台的重构版本。P0 的公开契约是 **HTTP `/api/v1`** 与 **WASM bot 插件 manifest/ABI**；服务间调用走 Kitex RPC（后续批次）。

## 当前状态

- **Plan 1（已落地）**：config / SQLite+MySQL / HTTP 包络 / X-Auth-* 身份 / channel / template / delivery outbox / OpenAPI / E2E。
- **Plan 2（已落地）**：WASM bot runtime（wazero）+ Go SDK + `webhook` / `feishu_bot` / `telegram` / `onebot` 四个插件；生产路径已从静态 catalog / noop notifier 切到 WASM host。

## 5 分钟跑通（本地，SQLite）

```bash
make bots         # 构建 4 个 plugins/bots/*.wasm（约 6.6MB/个）
make run          # migrate + :8080；run 自动依赖 bots
```

```bash
curl -s localhost:8080/api/v1/bots | jq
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

## Bot 插件（WASM）

bot 从第一天就是插件：主二进制不包含任何具体通道代码。

| Bot | Config | 能力 |
|---|---|---|
| `webhook` | `url`, `headers`(json), `secret`(password) | public |
| `feishu_bot` | `webhook_url`, `sign_secret`(password) | public |
| `telegram` | `bot_token`(password), `chat_id` | public |
| `onebot` | `api_base`, `access_token`(password), `target_type`, `target_id` | public, loopback |

- 插件 ABI：`bot_manifest` / `bot_validate` / `bot_send` / `bot_alloc` / `bot_free`，JSON over linear memory。
- host imports：`http_request` / `http_response_len` / `http_response_read` / `http_response_close` / `log` / `now_ms`。
- 沙箱：wazero、无 fs/env/socket、512 pages 内存上限、30s 调用超时、8MiB 响应上限、实例池（默认 4）。
- `allow_loopback` 仅对 manifest `network` 含 `loopback` 的插件生效；私网/链路本地/未指定地址一律拒绝。
- 插件源码在 `bots/<name>/main.go`，SDK 在 `sdk/go/botplugin`，host 在 `pkg/botplugin/wasm`。

构建：

```bash
bash script/build_bots.sh
# 或 make bots
```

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