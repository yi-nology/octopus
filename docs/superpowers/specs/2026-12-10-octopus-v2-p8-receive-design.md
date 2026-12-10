# octopus-v2 P8 Spec — Receive ABI（双向 bot：长轮询收消息 + IM 指令确认）

延续 P0–P7 spec。P8 补齐最后一块架构拼图：**让 bot 插件能从平台侧收消息**，并把 IM 消息接回
agent 会话状态机（`ok/deny/done <会话ID>`）与站内收件箱。

## 1. 问题与边界

guest 是同步 WASM reactor：无 goroutine、无回调宿主。双向 bot（企微智能机器人 WS、微信 ClawBot
长轮询、Telegram getUpdates 等）本质是「持续从远端拉/收消息」。P7 只有出站 `bot_send`，没有任何
入站通道。

**方案（长轮询实例模型）**：host 为每个 receive-capable 通道**独占一个实例**（不进发送池），
循环调用 guest 导出 `bot_receive(timeout_ms)`；guest 在单次调用内完成一次有界长轮询
（WS 帧等待 / HTTP getUpdates / 长轮询就绪即返回），返回消息数组。消息由 host 交给平台 sink。

**不做的**：guest 主动 push（WASI 无此能力）、host 向 guest 注入回调、多副本收消息去重
（bot 协议侧 cursor 语义由插件负责）、真实企微 WS/微信 ClawBot 协议实现（后续 bot 批次）。

## 2. ABI v1 增量（向后兼容）

manifest `capabilities.receive=true` 即声明实现该导出；`abi_version` 不变（可选导出）。

```text
bot_receive(ptr: u32, size: u32) -> u64        // 入参 JSON:
{"timeout_ms":25000,"config":{"bot_token":"..."}}
// 返回 (ptr<<32)|len，JSON:
{"messages":[{"chat_id":"...","from_id":"...","from_name":"...",
              "content":"ok 01J...","raw":"...","received_at_ms":1700000000000}],
 "error":{"code":"...","message":"..."}}    // error 非空 = 本次拉取失败
```

- 每次调用都携带完整 config（通道配置热更即时生效，guest 不需要额外的 configure 步骤）
- `timeout_ms` 是 guest 单次等待上限（默认 40s，覆盖微信 iLink 服务端 35s hold）；
  guest 必须在此之前返回（可返回空数组）
- 入站消息可选带 `reply_token` 语义的短生命周期凭证：guest 可写入 host 进程内
  `state_set`/`state_get`（按 bot 名隔离，重启即失），发送池实例读取——
  两条路径不共享 guest 内存（微信 context_token 桥接即此机制）
- 出站响应沿用 `bot_alloc` 分配、host `bot_free` 释放；入参/返回值均为 JSON
- 同实例复用：cursor（last update id / WS 游标）保存在 guest 实例内存，**不得把实例放回发送池**

## 3. Host 侧

`pkg/botplugin/wasm`：

```go
func (h *Host) StartReceive(ctx context.Context, bot, instanceKey string,
    cfg map[string]any, handler func(ctx context.Context, msgs []botplugin.InboundMessage),
) (stop func(), err error)
```

- 启动前校验：bot 存在、`Capabilities.Receive`、导出 `bot_receive` 存在（缺导出 fail-fast）
- 实例名 `bot/receive-<instanceKey>`（instanceKey=通道 public_id）；与发送池隔离
- 循环：`bot_receive(timeout)` → 消息按序交给 handler（同步，handler 应快速返回）→ 立即下一轮
- 失败语义：
  - guest 返回 error（远端 4xx/5xx 已吸收）：指数退避 1s→30s，实例保留
  - trap / host call 超时（`ReceiveCallTimeout=timeout+10s`，默认 50s）：实例已不可用，关闭并按退避重建
  - stop()：cancel ctx（`WithCloseOnContextDone` 会终止在途调用）→ 关闭独占实例
- 长轮询预算：默认 poll 40s（覆盖 iLink 35s hold）；guest HTTP 出站上限默认 60s，
  发送调用仍受 30s send CallTimeout 约束
- 指标：`octopus_bot_receive_total{bot,status}`（success/error/trap）、
  `octopus_bot_receive_messages_total{bot}`

## 4. SDK 侧

`sdk/go/botplugin`：

```go
type Receiver interface {
    Receive(ctx context.Context, timeout time.Duration) ([]InboundMessage, error)
}
func Serve(b Bot)   // 若 b 同时实现 Receiver，自动挂 bot_receive
```

- `HandleReceive(timeoutMS)`：receiver 未实现 → `{"error":{"code":"no_receiver"}}`
- receive 循环里的出站 HTTP 走既有 `HTTPDo`（`TimeoutMS=timeout`，SSRF 能力按 manifest 网络能力裁决）

## 5. 平台消费（internal/modules/receive）

### 5.1 Manager（通道发现 + 生命周期）

```go
type ChannelSource interface {
    ListReceiveChannels(ctx context.Context, typ string) ([]Channel, error) // enabled + 解密后配置
}
type Manager struct { host Host; src ChannelSource; handler Handler; interval time.Duration }
func (m *Manager) Run(ctx context.Context) error   // 启动即 reconcile，此后每 interval 一次
```

- 遍历 `host.Manifests()` 中 `Capabilities.Receive` 的 bot 类型
- desired key = 通道 public_id；`version`（updated_at）变化视为配置变更：停旧起新
- 通道 archive/disable → 下一轮 reconcile 停止；ctx 取消 → 全部停止
- 单通道启动失败只记日志，不拖垮其余通道

### 5.2 Sink（IM 指令 + 收件箱）

消息文本首 token（允许 `/` 前缀）解析：

| 输入 | 动作 | 回执 |
|---|---|---|
| `ok <session>` / `approve <session>` | agent 会话 approve（operator=from_name） | `✅ 已确认 会话 …` |
| `deny <session> [原因]` | deny（终态 done，记录原因） | `❌ 已拒绝 …` |
| `done <session>` | done | `✔️ 已结束 …` |

- `<session>` 必须是 ULID 形态（26 位 Crockford base32），避免把普通聊天 "ok 好的" 当指令
- 指令消息 → `SessionConfirmer.Confirm`（owner = 通道归属人）→ 回执经 `QuickEnqueue` 发回**同一通道**
- 非指令消息 → `InboxRecorder.Record`（source=通道类型，title=发送人，content=正文），不自动回复
  （防回声循环；自动回复留给 bot 自身或后续规则）
- 会话不存在 → 回执「会话不存在或已失效」；其他错误 → 「操作失败，请稍后重试」（不回显内部错误）

## 6. 装配

```go
receiveSrc := receivechannel.New(channelApp)          // channelapp.ListSnapshots → receive.Channel
receiveSink := receiveapp.NewSink(agentAdapter, deliveryAdapter, inboxAdapter, clock.System{})
receiveMgr := receiveapp.NewManager(botHost, receiveSrc, receiveSink, time.Minute)
async.Supervise(ctx, receiveMgr.Run, async.WithTask("receive-manager"))
```

`channel.App` 新增系统面只读方法 `ListSnapshots(ctx, typ)`（enabled、全 owner、解密 secret），
仅供平台后台组件使用，不经 HTTP 暴露。

## 7. 验收

1. 全量门禁全绿；既有 18 bot 加载/发送零回归（receive 为可选导出）
2. host 单测：fixture 长轮询 bot → 消息送达 handler；stop 后循环退出；trap 后实例重建继续拉取
3. E2E（SQLite + 真 WASM fixture + 真 delivery/agent/inbox）：
   - 通道创建 → manager 启动 receive 实例
   - 推 `ok <会话ID>` → 会话 approve（acked_by=发送人、last_ack_action=approve）
   - 同通道收到回执 send job；非指令消息落 inbox
   - 通道 disable/配置更新 → 循环重启/停止

## 8. 已落地真实插件（2026-12-10 后续批次）

纯 HTTP 长轮询即可实现的三类平台已接入（manifest `capabilities.receive=true`）：

| bot | 收消息 | 游标 | 过滤 |
|---|---|---|---|
| `telegram` | `GET getUpdates?timeout=N&offset=` | last update_id+1 | 仅配置 chat_id、人类文本（`is_bot=false`） |
| `matrix` | `GET /_matrix/client/v3/sync?since=&timeout=` | `next_batch`；首轮 sync 只取游标跳过 backlog | 自身 sender、非 `m.text/m.notice`、非目标房间 |
| `mattermost` | `GET /api/v4/channels/{id}/posts?since=ms` | 最大 `create_at`（首轮从当前时刻起） | 自身 user_id、`type!=""` 系统消息、空正文 |
| `weixin_claw` | `POST /ilink/bot/getupdates`（hold 35s） | `get_updates_buf`；首批只取游标 | 仅配置 to_user_id、文本 item |
| `slack` | `GET conversations.history?oldest=&inclusive=false` | 最大 `ts`；首轮取最新一条 | 自身/机器人/子类型事件/空正文；需 history scope |
| `wecom_bot` | host WebSocket `wss://openws.work.weixin.qq.com`（AIBot） | WS 长连接 + `req_id` | 文本回调；心跳 25s、连续 2 次无 pong 重连 |

双模式 bot 用 manifest `receive_required` 声明启动收消息所需的配置键
（如 slack 需要 `bot_token`+`channel`，wecom_bot 需要 `bot_id`+`bot_secret`）：
不满足时 `StartReceive` 返回 `ErrReceiveUnsupported`，manager 记住该配置
版本不再重试——webhook-only 通道不会产生无意义的错误日志或实例化。

AIBot WS 桥接：host 新增 `ws_open/ws_read/ws_write/ws_close` import（拨号层
重新解析并校验 IP，防 DNS rebinding）。receive 实例完成 `aibot_subscribe`
握手并把 WS handle + 最近回调 `req_id` 写入 host `state_set`；发送池实例在
`bot_send` 里读回后发送 `aibot_respond_msg`（AIBot 只接受带该 req_id 的回复）。
连接归属 guest 实例，实例销毁时 host 关闭其全部 WS。同一 AIBot 只允许一个
octopus 实例（第二个连接会收到 `disconnected_event` 互踢）。

`wecom_bot` 同时保留群机器人 webhook 出站（text/markdown/image/JSON 透传）。

微信回执桥接：Receive 把每条消息的 `context_token` 写入 host `state_set`
（key=`ctx:<bot_token>|<user>`，按插件名隔离），发送池实例在 `bot_send` 里
`state_get` 取最新 token 后调 sendmessage。进程内存储，重启后需等一条新入站
消息才能回复（与 iLink 语义一致：token 必须来自真实入站消息）。

未落地及原因：`openclaw`（本机网关仅出站语义）。