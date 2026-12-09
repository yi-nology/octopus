# octopus-v2 P4 Spec — Integration Surface (API Key + /api/v1/ext)

延续 P0–P3 spec。P4 落集成方 API Key：只存哈希的 `api_keys` 表、`X-API-Key` 鉴权中间件、`/api/v1/ext/*` 使用面。

## 1. Scope

**做**：
- `api_keys` 表：**只存 sha256(key)**；`key_prefix`（`ok_`+9hex，前 12 字符）带索引定位候选；明文仅创建响应返回一次
- 管理面（X-Auth 身份）：`/api/v1/apikeys` CRUD；名称 / 限流配额（`rate_limit_per_min`，0=默认 60）/ 启停；非 admin 仅本人；列表不回明文
- 使用面 `/api/v1/ext/*`（免网关身份，auth skip 前缀）：
  - `APIKeyAuth` 中间件：**先剥入站 `X-Auth-*` 头**（skip_auth 路径客户端可伪造）→ `X-API-Key` 或 `Authorization: Bearer ok_…` 取凭证 → prefix 定位 + 常数时间哈希比对（无效/停用同一 401 语义）→ 按 key 令牌桶限流（`rate_limit_per_min` 或默认 60，burst 10，429+Retry-After）→ 注入 `X-Auth-User-ID`=key 归属人（下游 scope 逻辑零改动）→ `last_used_at` 60s 节流回写（进程内节流 + 同步写）
  - `POST /api/v1/ext/send/quick`：`{channel_id, content}` → QuickEnqueue（owner scope 即 key 归属人）
  - `GET /api/v1/ext/agent/ack?session_id=`：API-Key 版 ack 轮询（与 P2 的 ingest-token 版并存）

**不做**：网关侧免 JWT 前缀配置（部署侧动作）；权限码 catalog（v2 无 iam 登记，scope 由 owner 语义承载）；scope 细粒度授权（P4 owner 全量通道）。

## 2. 表

`api_keys`：id/public_id/owner_id/name/key_hash(sha256 hex, unique)/key_prefix(varchar16, index)/rate_limit_per_min/enabled/last_used_at/created_at/updated_at。bool 列不带 gorm default 标签。

## 3. API

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/v1/apikeys` | 列表（admin 全量），回 prefix/last_used，不回明文 |
| POST | `/api/v1/apikeys` | 创建，响应一次性返回 `key` 明文 |
| PATCH | `/api/v1/apikeys/{id}` | 名称/配额/启停（owner scope） |
| DELETE | `/api/v1/apikeys/{id}` | 删除（owner scope） |
| POST | `/api/v1/ext/send/quick` | `X-API-Key` 凭证，202 |
| GET | `/api/v1/ext/agent/ack?session_id=` | API-Key 凭证 ack 轮询 |

凭证解析顺序：`X-API-Key` 头优先，其次 `Authorization: Bearer <key>`（`ok_` 开头才认）。

## 4. 语义细节

- key 生成：`ok_` + 32hex（crypto/rand）；prefix = 前 12 字符；hash = sha256 全串 hex
- prefix 定位候选后 **常数时间** `hmac.Equal` 比对全量哈希；未命中/停用 → 同一 `401 invalid credential`
- 限流键 = key public_id；`rate_limit_per_min<=0` 用默认 60；复用 `platform/keyedlimiter`（burst 10，429 + Retry-After）
- `last_used_at` 回写：进程内 `sync.Map` 节流（60s），到期才同步 UPDATE（不丢事件、不加 goroutine）
- 中间件在鉴权前 `delRequestHeader` 清 `X-Auth-User-Id/Username/Role-Ids`，防伪造残留

## 5. 验收

1. 全量门禁全绿。
2. E2E：管理面建 key（明文一次性）→ ext/quick 出站成功（owner scope 生效）→ 错 key 401 → 停用后 401 → burst 耗尽 429 → 管理面改配额生效。
