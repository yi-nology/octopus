# octopus-v2 P2 Spec — Agent Collaboration

延续 P0/P1 spec。P2 把 v1 的 agent 通知闭环在 v2 架构上重建：`internal/modules/agent` 会话状态机 + HTTP 确认 + agent 侧 ack 回传 + 待确认升级提醒。

## 1. Scope

**做**：
- `agent_sessions` 会话状态机：agent 事件（经 P1 ingress 的 `source=agent` 管线）按 `session_id` 聚合为有状态会话；`session_id` 为空的通知不入会话（保持无状态渲染扇出）
- 待确认通知自动追加确认提示行（会话 public_id），确认入口 = HTTP（IM 指令依赖 receive ABI，随入向 bot 批次落地，P2 不做）
- `POST /api/v1/agent/sessions/{id}/confirm`：approve / deny / done 三动作，同一状态机
- agent 侧回传：`GET /api/v1/ingest/{token}/agent/ack?session_id=...`（token 即凭证，hooks 已持有；401 免身份模型下不引入 P4 的 API Key）
- 待确认升级提醒 worker：waiting 态 + 未 ack + 到期 → 重发最近通知，限次
- 会话列表/详情（state/priority/agent 过滤），waiting 高亮由前端消费 state 字段实现

**不做（后续批次）**：IM 指令确认 `ok/deny <id>`（需双向 bot，P6 前的 receive ABI 批次）、inbox 站内信（P3）、API Key（P4，届时 ack 端点可平滑迁 X-API-Key）、网页 `/sessions` 前端页（P5）。

## 2. 状态机（与 v1 对齐）

事件 → 状态（`reminderWorthy`）：`permission_request→waiting_permission(true)`、`input_required→waiting_input(true)`、`error→error(false)`、`session_end→done(false)`、其余→`running(false)`。

优先级：permission_request / input_required → urgent；error → normal；其余 → info；payload 显式 `priority`（info/normal/urgent）覆盖。

新事件重置确认与提醒计数（done/error 会话收到新事件视为会话延续）；进入 waiting 态时清空旧 ack。

确认（三动作同核）：
- `approve` → running；`deny` → done（可带 reason）；`done` → done
- ack 元数据：`acked_by`（X-Auth username）、`acked_at`、`ack_reason`、`last_ack_action`（approve/deny/done）
- ack 即停提醒：escalated_count 归零、last_escalated_at 清空

## 3. 集成方式（ingress hook）

ingress app 增加可选 `SessionHook`（`WithSessionHook` setter，避免改构造器破坏既有测试）：

```go
// ingress/port
type SessionHook interface {
    // PrepareAgentNotification 仅对 source=agent 且 session_id 非空调用；
    // 追加提示行后的内容 + 会话 public_id。
    PrepareAgentNotification(ctx context.Context, ownerID string, rule *domain.Rule,
        ev domain.Event, content string, now time.Time) (string, string, error)
}
```

管线在渲染后、投递前调用；`IngestResult` 增加 `session_id`（public）。会话升级配置快照取命中规则的 `escalate` 节（无规则/无 escalate 节则无提醒）。

## 4. 表 / API

`agent_sessions`：id/public_id/owner_id/ingest_id/session_id/agent/state/reminder_worthy/priority/last_event/last_message/last_notification/project/branch/model/acked_by/acked_at/ack_reason/last_ack_action/escalate_targets_json/escalate_after_min/escalate_max/escalated_count/last_escalated_at/first_seen_at/last_event_at/created_at/updated_at；unique(owner_id, session_id)，index(owner_id, state)、index(owner_id, last_event_at)、index(reminder_worthy)。

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/v1/agent/sessions` | 列表（state/priority/agent 过滤 + 分页，按 last_event_at 倒序） |
| GET | `/api/v1/agent/sessions/{id}` | 详情 |
| POST | `/api/v1/agent/sessions/{id}/confirm` | 确认 `{action, reason}`，非 admin 仅本人会话 |
| GET | `/api/v1/ingest/{token}/agent/ack?session_id=` | 免身份轮询：`{ack:{action,by,reason,at}}` 或 `ack:null`；会话不存在 404 |

ack 端点走 ingest 限速（hooks 轮询间隔 ≥2s，远低于 120/min）。

## 5. 提醒语义

waiting 态 + 未 ack + `escalate_after_min>0` + count<max（默认 3）+ 到期（max(last_event_at, last_escalated_at)+after）→ 重发 `⏰ [提醒 xN] ` + `last_notification`（含提示行）到升级通道；ack/新事件重置。

## 6. 验收

1. 全量门禁：vet / `go test -race` / staticcheck / govulncheck 全绿。
2. E2E：agent permission_request 事件 → 会话 waiting_permission + 通知带提示行 + `session_id` 透出 → HTTP confirm approve → 会话 running、ack 记录、提醒停止 → ack 轮询返回 approve；deny 带原因路径；done 路径。
3. 无 session_id 的事件不入会话；reminder due 判定与限次正确。
