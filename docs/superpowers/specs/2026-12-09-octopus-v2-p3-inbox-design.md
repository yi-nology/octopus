# octopus-v2 P3 Spec — Inbox & Subscribers

延续 P0/P1/P2 spec。P3 落三件事：站内收件箱、订阅偏好（含路由动作订阅人解析）、digest 定时摘要。

## 1. Scope

**做**：
- `internal/modules/inbox`：入站接入每条实际投递的事件落一条 `inbox_items`（owner=接入端点归属人，内容=首个投递组内容，agent 事件含确认提示行）；列表（unreadOnly/source/priority 过滤 + 分页 + unreadCount）、单条/全部已读、未读数
- `internal/modules/subscriber`：订阅偏好（uid 唯一、偏好通道列表、订阅来源过滤、免打扰窗口支持跨午夜、启用态）；CRUD（非 admin 仅本人，username 读 X-Auth）；路由规则动作新增 `subscribers: ["<uid>"]`——投递时按偏好解析为各自通道集合，与直连通道合并去重；未知/停用订阅人静默跳过
- digest：`digest_configs`（owner + 绑定通道/模板 + window_hours + enabled）；内置 DigestWorker 每小时 tick，到期聚合归属人「自上次 digest 以来」未消化 inbox 行 → `digestCount/digestWindow/digestItems`（最多 50 条 + 另有 N 条）→ 绑定模板或默认摘要渲染 → QuickEnqueue → 行标记 digested；空跑跳过；发送失败不标记（下轮重聚合）

**不做（后续批次）**：IM 已读联动（receive ABI 批次）、digest 的外部 cron 触发（v1 zeus task 模式，v2 内置 worker 替代）、API Key（P4）、前端页（P5）。

## 2. 集成方式（ingress 可选 hook，同 P2 模式）

```go
// ingress/port
type InboxRecorder interface {
    Record(ctx context.Context, ownerID string, ev domain.Event, content string, now time.Time)
}
type SubscriberResolver interface {
    Resolve(ctx context.Context, subscriberUIDs []string, source, priority string, now time.Time) []string
}
```

- `WithInboxRecorder`：两条管线投递成功（delivered>0）后调用（fire-and-forget，失败仅日志）；被 dedup/silence/过滤丢弃的事件不落箱
- `WithSubscriberResolver`：规则动作通道 = `action.channels ∪ resolver.Resolve(action.subscribers)`；resolver 未挂载时 subscribers 动作跳过

## 3. 表 / API

`inbox_items`：id/public_id/owner_id/source/priority/title/content/read_at/digested_at/created_at；index(owner_id, read_at)、index(owner_id, created_at)、index(owner_id, digested_at)。

`subscribers`：uid(varchar64 PK 语义，unique)、channels_json/sources_json/quiet_start_min/quiet_end_min/enabled/created_at/updated_at。

`digest_configs`：id/public_id/owner_id/name/channel_id(public)/template_id(public,可空)/window_hours/enabled/last_digest_at/created_at/updated_at；index(enabled, last_digest_at)。

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/v1/inbox` | 列表（unread_only/source/priority + 分页），响应带 `unread_count` |
| POST | `/api/v1/inbox/read` | `{ids:[public_id]}` 或 `{all:true}` |
| GET | `/api/v1/inbox/unread_count` | `{count}` |
| GET/POST | `/api/v1/subscribers` | 本人偏好（admin 查全量列表）；upsert 语义（同 uid 二次创建=更新） |
| PATCH | `/api/v1/subscribers/{uid}` | 更新（非 admin 仅本人） |
| DELETE | `/api/v1/subscribers/{uid}` | 删除（非 admin 仅本人） |
| GET/POST | `/api/v1/digests` | digest 配置 CRUD |
| GET/PATCH/DELETE | `/api/v1/digests/{id}` | 详情/更新/删除（owner scope） |

## 4. 语义细节

- **免打扰窗口**：quiet_start_min/quiet_end_min 为当日分钟偏移；start<end 常规、start>end 跨午夜、start==end 未启用；窗口内非 urgent 跳过，**urgent 无视免打扰**
- **来源过滤**：订阅 sources 为空 = 全部来源；非空按 ingress source 精确匹配
- **digest 聚合**：`digested_at IS NULL AND created_at > cutoff`，cutoff = last_digest_at（零值则 now-window）；items 上限 50 条展示 + `另有 N 条`；发送成功才标记（digested_at=now、推进 last_digest_at）
- read（站内已读）与 agent ack（P2）相互独立

## 5. 验收

1. 全量门禁全绿。
2. E2E：ingest 事件 → inbox 行（未读）→ unread_count → read → 归零；规则动作 subscribers+channels 合并去重投递；免打扰窗口/urgent 语义；digest 到期聚合发送 + 标记，空跑不发送。
