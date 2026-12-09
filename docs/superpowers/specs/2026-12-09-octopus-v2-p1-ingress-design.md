# octopus-v2 P1 Spec — Ingress & Routing

延续 `2026-12-09-octopus-v2-p0-design.md`（P0 已落地）。P1 把 v1 的告警接入与声明式路由在 v2 架构上重建：新模块 `internal/modules/ingress`，出站投递复用 P0 delivery outbox。

## 1. Scope

**做**：
- 接入端点（ingest endpoint）：`POST /api/v1/ingest/{token}`（免身份、按 token 令牌桶限速），source ∈ `prometheus / zeus / agent`；token 服务端生成、明文存储（URL 凭证，rotate 接口支持轮换）
- 三类 source 解析器（host 侧 Go，非 WASM；入向 bot 的 receive ABI 属 P2+）：prometheus（兼容 alertmanager v4 与 grafana flavor）、zeus（zeus-task 推送）、agent
- 声明式路由规则（JSON 存 ingest 行内，不单独建表）：match / silence / enrich / dedup / actions / escalate；未命中回退隐式默认规则（severity_filter + ignore_resolved + targets + default_template）
- 告警工单 `alert_tickets`：`ingest_id+fingerprint` 唯一，firing/resolved，去重抑制计数、升级配置快照与计数；手动关单
- 升级 worker：firing 工单超期未恢复 → 重发 `last_message`（带 `⏰ [升级提醒 xN]` 前缀）到升级通道，限次
- 表达式：`github.com/expr-lang/expr` 对字符串模板变量求值（match.expr / action.if / silence.expr）

**不做（后续批次）**：receive ABI 的入向 WASM bot、订阅人（P3）、inbox/digest（P3）、agent_session（P2）、API Key（P4）、grafana 独立 source（并入 prometheus 解析器）。

## 2. 架构

```
POST /api/v1/ingest/{token}（免身份 + keyed 限速）
  → IngestRepository.FindByToken
  → source parser（prometheus/zeus/agent）→ Event
  → pipeline（domain 纯函数）：
      选规则（首条命中，否则隐式默认）→ silence → enrich
      → dedup（firing；工单内窗口计数）→ 动作渲染（模板优先级）→ 目标通道
  → resolved：按指纹关单
  → firing + (dedup|escalate)：upsert 工单（快照 escalate）
  → delivery.QuickEnqueue（每动作组一份内容，逐通道出站）
  → escalate worker（30s tick）重发超期 firing 工单
```

模块依赖：`ingress` 只 import `template/port.Renderer` 与自有 `port.Deliverer`（由 delivery app 适配）；delivery 不反依赖 ingress。

## 3. 契约

### 3.1 路由规则 JSON（存 `ingests.config_json.rules[]`）

与 v1 同形（字段语义一致，ID 全部改 public_id 字符串）：

```json
{
  "name": "prod-critical",
  "match": {"source": "prometheus", "severity": ["critical"], "labels": {"env": "prod"}, "expr": "env == \"prod\""},
  "silence": [{"match": {"alertname": "PlannedMaintenance"}, "until": "2026-10-01T00:00:00Z"}],
  "enrich": {"env": {"cn-north": "北京机房"}},
  "dedup": {"group_by": ["alertname", "instance"], "window_seconds": 300},
  "actions": [{"if": "severity == \"critical\"", "channels": ["01J..."], "template_id": "01J..."}],
  "escalate": {"after_minutes": 30, "channels": ["01J..."], "max_repeats": 3, "template_id": "01J..."}
}
```

校验：expr 语法（expr-lang compile）；channels/template_id 归属校验（owner scope，防跨租户投递）；dedup.group_by 非空变量名；until 为 RFC3339。

### 3.2 Event（parser 输出）

`Event{Source, Status(firing|resolved), Severity, Title, Labels, Vars map[string]string, DefaultTemplate, DefaultFingerprint}`

### 3.3 表

`ingests`：id/public_id/owner_id/name/source/token(唯一索引)/status/config_json(路由契约)/created_at/updated_at；归档语义同 channels。
`alert_tickets`：id/public_id/owner_id/ingest_id/fingerprint/source/status/severity/title/last_message/first_seen_at/last_notified_at/resolved_at/suppressed_count/escalate_targets_json/escalate_after_min/escalate_max/escalated_count/last_escalated_at；unique(ingest_id, fingerprint)，index(status, last_notified_at)。

## 4. API

| Method | Path | 说明 |
|---|---|---|
| POST | `/api/v1/ingests` | 建接入端点（token 服务端生成，响应一次性返回） |
| GET | `/api/v1/ingests` | 列表（token 脱敏为前 8 位） |
| GET/PATCH/DELETE | `/api/v1/ingests/{id}` | 详情/PATCH 校验同 create/归档 |
| POST | `/api/v1/ingests/{id}/rotate-token` | 轮换 token |
| POST | `/api/v1/ingest/{token}` | 免身份推入（`?template_id=` 覆盖），202 `{accepted, suppressed, ticket}` |
| GET | `/api/v1/tickets` | 工单列表（status/source/ingest_id 过滤 + 分页） |
| GET | `/api/v1/tickets/{id}` | 工单详情 |
| POST | `/api/v1/tickets/{id}/resolve` | 手动关单（owner scope） |
| POST | `/api/v1/sends/quick` | 免模板快速发送（P1 为 ingress 配套，`{channel_id, content}` 202） |

鉴权：`/api/v1/ingest/` 前缀免身份（auth middleware skip）；其余按 P0 X-Auth-* 语义。

## 5. 管线语义（与 v1 对齐）

1. **选规则**：首条命中（match 各字段 AND；labels 子集精确匹配；expr 对 vars 求值）；未命中 → 隐式默认规则。
2. **silence**：match（labels 子集）或 expr 任一命中即丢弃，`until` 过期自动失效。
3. **enrich**：`vars[k] = mapping[vars[k]]`（命中才覆盖）。
4. **dedup**（仅 firing；resolved 直接放行）：fp = sha256(group_by 变量值)（缺变量跳过该变量），无 group_by 用 Event.DefaultFingerprint；查 firing 工单，`now - last_notified_at < window` → 原子自增 suppressed、丢弃；放行时 `vars["suppressedCount"]` 透出历史抑制数。
5. **渲染**：`?template_id=` > action.template_id > ingest.default_template_id > source 内置默认模板（RenderText）。模板不存在/渲染失败 → 该动作组丢弃（不阻断其余动作）。
6. **投递**：每动作组一份内容，逐通道 QuickEnqueue（内容直发，通道 disabled 报错逐通道落 attempt）。
7. **工单**：resolved → 按 fp 关单；firing 且规则含 dedup|escalate → upsert（escalate 快照，`escalate_targets` 存 public_id JSON）。
8. **升级**：NextEscalateAt = max(last_notified, last_escalated) + after_minutes；count < max_repeats（默认 3）→ 重发 `⏰ [升级提醒 xN] ` + last_message 到升级通道。

## 6. 限速

`internal/platform/keyedlimiter`：oekit `concurrency/ratelimit.KeyedLimiterOf` 薄适配（AllowWithRetryAfter 三句胶水，照 v1 keyedlimiter 收编口径）。ingest 端点按 token 120/min、burst 20、表上限 1 万、超限 429+Retry-After。

## 7. 验收

1. `go vet` / `go test -race ./...` / staticcheck / govulncheck 全绿。
2. E2E：建 ingest（prometheus，规则含 dedup+escalate+expr match）→ 推 alertmanager 载荷两次（第二次窗口内被抑制）→ 工单 firing、jobs 只一批 → 手动构造超期 → escalate tick 重发带前缀 → 推 resolved → 工单 resolved、升级停止。
3. 无规则 ingest 走隐式默认规则；severity/ignore_resolved 生效。
4. expr/归属校验：非法 expr 400；引用他人 channel/template 400。
