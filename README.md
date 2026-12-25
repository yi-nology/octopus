# octopus

[![ci](https://github.com/yi-nology/octopus/actions/workflows/ci.yml/badge.svg)](https://github.com/yi-nology/octopus/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go)](go.mod)
[![网站](https://img.shields.io/badge/官网-yi-nology.github.io%2Foctopus-blue?logo=github)](https://yi-nology.github.io/octopus/)

**octopus** —— 消息模板 + 发送编排平台。核心是 **WASM bot 插件架构**：21 种通道
（Webhook / 邮件 / 飞书 / 企业微信 / 钉钉 / Telegram / Slack / Discord / 微信 ClawBot /
企微 AIBot / OneBot（QQ）/ QQ 官方 / LINE / KOOK / Matrix / Mattermost / Satori 等）
以 wazero 沙箱插件接入，新增通道类型零核心改动；告警接入（Prometheus / zeus 任务 /
智能体）+ 声明式路由编排、agent 通知闭环（IM 指令确认）、站内收件箱 / digest、
集成方 API Key、Vue 3 管理台。

- 🌐 官网 / 文档 / 在线 API 文档：<https://yi-nology.github.io/octopus/>
- 🎬 可跑的端到端演示：[`demo/demo.sh`](demo/demo.sh)（一条命令跑通 发送 / 告警接入 / agent 确认 / 模板市场 / 媒体附件全链路）
- 🗄️ 旧版（已归档维护模式）：<https://github.com/yi-nology/octopus-v1>

> English: octopus is a message template & delivery orchestration platform with sandboxed
> WASM bot plugins (21 channels), alert ingress with declarative routing, agent notification
> loop closure, inbox/digest, integrator API keys and a Vue 3 admin UI. The previous
> generation lives on (archived) at [octopus-v1](https://github.com/yi-nology/octopus-v1).

## 当前状态

- **P0（已落地）**：config / SQLite+MySQL / HTTP 包络 / X-Auth-* 身份 / channel / template / delivery outbox / WASM bot runtime + SDK + `webhook` / `feishu_bot` / `telegram` / `onebot` 四个插件 / OpenAPI / E2E。
- **P1（已落地）**：告警接入 + 路由规则 —— `ingests` 接入端点（prometheus / zeus / agent，免身份 token 入口 + 按 token 限速）、声明式路由规则（match / silence / enrich / dedup / actions / escalate，expr 表达式）、`alert_tickets` 工单（去重抑制计数、升级链快照、手动关单）、升级 worker。
- **P2（已落地）**：agent 通知闭环 —— `agent_sessions` 会话状态机（running / waiting_permission / waiting_input / done / error，session_id 聚合）、待确认通知自动追加确认提示行、HTTP 确认（approve / deny / done）、agent 侧 ack 轮询回传、待确认提醒 worker。
- **P3（已落地）**：站内收件箱 + 订阅偏好 + digest —— `inbox_items`（每条实际投递事件落箱，unread/source/priority 过滤、单条/全部已读、未读数）、`subscribers` 订阅偏好（偏好通道、来源过滤、免打扰窗口跨午夜、urgent 直通；规则动作 `subscribers: ["uid"]` 与直连通道合并去重）、digest 定时摘要（`digest_configs` + 内置 hourly worker 聚合未消化行 → 摘要出站 → 标记；发送失败不标记下轮重聚合）。
- **P4（已落地）**：集成方 API Key —— `api_keys` 只存 sha256（`ok_` 前缀索引定位），明文仅创建响应返回一次；`X-API-Key`/`Bearer ok_…` 鉴权中间件（先剥伪造 X-Auth 头、常数时间比对、无效/停用同一 401、按 key 令牌桶 429+Retry-After、注入归属人身份、last_used_at 60s 节流回写）；`/api/v1/ext/send/quick` 与 `/api/v1/ext/agent/ack` 使用面。
- **P5（已落地）**：Vue 3 管理台 —— Dashboard / 通道 / 接入端点 / 模板 / 发送 / 工单 / Agent 会话 / 收件箱 / 订阅 / API 密钥 / Digest / Bot 插件 12 页；通道表单按 bot manifest 动态渲染；产物 `go:embed` 进二进制（`web/dist`），SPA history 回退。
- **P6/P7（已落地）**：bot 插件扩展到 18 个（slack/discord/dingtalk_bot/kook/qq_official/line/matrix/mattermost/satori + 微信/企微/钉钉/飞书应用消息 + email SMTP）；SMTP 走新增的 `smtp_request` host import 与 `private` 网络能力（内网中继）。P8 追加 `weixin_claw` 与 `wecom_bot`，当前共 21 个。
- **通用化 Phase 3（已落地）**：**媒体附件**——`/api/v1/media` 上传/下载/列表/删除（≤5MiB，BLOB 入库、owner scope、下载强制 attachment+nosniff 防存储型 XSS），`sends`/`sends/quick` 带 `media_id` → payload metadata 携带 base64 → WASM 出站消费（telegram `sendPhoto` multipart、钉钉图片 base64+md5），前端 Sends 页附件上传+选择；**模板预览**——`POST /api/v1/templates/preview` 实时渲染（不落库不投递，纯 text/template 无 FuncMap 安全）+ 模板编辑器内预览面板。同批补齐：**企微群机器人图片**（base64+md5，与钉钉同构）、**飞书应用图片**（`im/v1/images` 素材上传 → image_key → img 消息）、**ntfy Actions**（JSON actions → 正文可点行 + `vars.actions` 透传，http/view 渲染、未知类型跳过）、**模板导出/导入**（`GET /templates/{id}/export` 下载 JSON + 前端导入回填，重名 409）。同批再补：**slack media**（`files.getUploadURLExternal` 三步上传 → `completeUploadExternal` 分享到频道，webhook-only 明确报错）、**discord media**（`payload_json`+`files[0]` multipart，webhook/bot 双模式同构）、**模板市场**（`visibility` 列迁移 20261213_01：PATCH `visibility=public` 发布、`GET /templates?scope=market` 全员已发布列表、`POST /templates/import` 复制导入重名自动加序号、私有模板他人导入统一 404；前端发布/取消发布按钮 + 市场浏览导入卡片）。Phase 3 全部落地。
- **通用化 Phase 2（已落地）**：**出站回调 webhook**——投递终态（succeeded/failed）反向 POST 到集成方（`X-Octopus-Signature: sha256=HMAC-SHA256(body, secret)`、`X-Octopus-Event`、`X-Octopus-Delivery` 幂等键；5xx/网络 1s/3s 退避重试最多 3 次，4xx 不重试；`allow_loopback` 显式放行内网回调；管理面 `/api/v1/webhooks` CRUD + 一键测试，密钥仅创建时回显）；入站方言扩展**飞书/钉钉/企微**三种自定义机器人载荷（与其出站 webhook 同形，工具零改造）；**评估结论：不内置 cron**——`generic` 事件源让任意调度器（zeus task/crontab/CI）触发完整管线，digest 已覆盖周期聚合，调度仍归 zeus task（见设计文档）。
- **通用化 Phase 1（已落地）**：`generic` 通用事件源（任意 JSON/纯文本 → 统一 Event，键序无关指纹）+ 协议方言入站（ntfy PUT/POST、Slack Incoming Webhook——既有生态客户端零改造接入，同 token 同管线）；深测修复：静态资源免身份（standalone 管理台 401）、未知 API 路径统一包络 404、auth skip 前缀精确化。路线图见 `docs/superpowers/specs/2026-12-12-octopus-general-platform-design.md`（Phase 2 = 内置 cron 定时 + 出站回调 webhook）。
- **P8（已落地）**：双向 bot receive ABI —— `capabilities.receive` + 可选 `bot_receive` 导出（每次携带完整 config），host 为每个通道维护独立收消息实例（发送池隔离、错误退避、trap 重建）；`internal/modules/receive` 自动发现/启停/热更通道循环，IM 指令 `ok/approve|deny|done <ULID>` 接 agent 确认状态机并回执同一通道，普通消息落站内收件箱。真实 receive 插件：`telegram`（getUpdates）、`matrix`（/sync）、`mattermost`（频道 posts 轮询）、`weixin_claw`（iLink getupdates + host state KV 桥接 context_token）、`slack`（conversations.history 轮询）、`wecom_bot`（AIBot WebSocket）。

## 5 分钟跑通（本地，SQLite）

```bash
make bots         # 构建 21 个 plugins/bots/*.wasm
make frontend     # 构建管理台前端（产物 web/dist，go:embed）
make run          # migrate + :8080；run 自动依赖 bots + build（含 frontend）
```

```bash
curl -s localhost:8080/api/v1/bots | jq
```

本地 `etc/config-local.yaml` 配了 `auth.dev_user_id: "dev-user"`，不带 `X-Auth-*` 头时按该用户调试；生产必须由网关注入 `X-Auth-User-Id`，未注入返回 401。

配置统一放在 `etc/config-{env}.yaml`（`local` / `prod`），由 `oekit/core/config` 的
`LoadBootstrap` 严格模式加载，`octopusd` / `octopus-migrate` 用 `-env`（默认 `local`，可用
`OCTOPUS_ENV` 覆盖）选择环境；环境变量通过 oekit `env` tag + `ApplyEnvOverlay` 覆盖 YAML
（如 `OCTOPUS_ENCRYPTION_KEY`、`OCTOPUS_SERVER_ADDR`、`LOG_LEVEL`），本地可选 `.env`
（`oekitconfig.LoadDotEnv`）。日志走 `oekit/logx`（YAML `log.level` / `LOG_LEVEL` 控制级别）。

## 容器部署（Docker）

```bash
docker build -t octopus .

# 数据目录：镜像以 distroless nonroot（uid 65532）运行，目录须对它可写；
# k8s 用 PVC + securityContext.fsGroup: 65532。
mkdir -p ./octopus-data && chmod 777 ./octopus-data
DSN='file:/data/octopus.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)'

# 1) 先建表/升级 schema（独立的 migrate 二进制，与 k8s initContainer/Job 同形）
docker run --rm --entrypoint /octopus-migrate \
  -e OCTOPUS_ENCRYPTION_KEY=... -e OCTOPUS_DATABASE_DSN="$DSN" \
  -v "$PWD/octopus-data:/data" octopus -env prod
# → {"message":"migrations applied"}

# 2) 再启动服务（镜像默认 ENTRYPOINT=/octopusd、CMD=-env prod）
docker run -d -p 8080:8080 -p 9090:9090 \
  -e OCTOPUS_ENCRYPTION_KEY=... -e OCTOPUS_DATABASE_DSN="$DSN" \
  -v "$PWD/octopus-data:/data" octopus
```

- **必须先跑 migrate**：`octopusd` 不做自动建表/迁移。漏掉这一步时全新库会持续报
  `SQL error`（no such table）且业务功能不可用——`/health` 只探 DB 连通性，此时仍返回 200。
- `etc/config-prod.yaml` 缺省 DSN 落在 `/tmp`，**每个容器实例各自独立的临时目录**：不挂卷时
  数据随容器销毁，migrate 容器与业务容器也不共享——两步流程必须用共享卷或 MySQL。
- 持久化换 MySQL：`-e OCTOPUS_DATABASE_DRIVER=mysql`
  `-e OCTOPUS_DATABASE_DSN='u:p@tcp(host:3306)/octopus?parseTime=true&loc=Local&charset=utf8mb4'`。
- 镜像无 shell（distroless），入口按需覆盖：`docker run --rm --entrypoint /octopus-migrate <img> -env prod`。
- 21 个 bot 插件在镜像内 `/plugins/bots`，启动时全量加载完成后才开始监听 HTTP（本机实测
  25~80 秒，随机器负载波动）——readinessProbe 的 `initialDelaySeconds` 要留够。
- 生产鉴权由网关注入 `X-Auth-*`；直连容器不带身份头时业务接口返回 401（预期行为）。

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
| POST | `/api/v1/sends` | 入队发送（可带 `media_id`），202 |
| POST | `/api/v1/sends/quick` | 免模板直发，202 |
| GET | `/api/v1/sends/{id}` | job + attempts |
| POST/GET | `/api/v1/ingests` | 接入端点 CRUD（token 建档时一次性返回） |
| GET/PATCH/DELETE | `/api/v1/ingests/{id}` | 详情（含接入地址）/ 更新 / 归档 |
| POST | `/api/v1/ingests/{id}/rotate-token` | 轮换接入凭证 |
| POST | `/api/v1/ingest/{token}` | **免身份**推入（Alertmanager webhook 指向这里），202 |
| PUT/POST | `/api/v1/ingest-ntfy/{token}` | **ntfy 方言**（base-url+topic=token，原生 ntfy 客户端零改造），202 |
| POST | `/api/v1/ingest-slack/{token}` | **Slack Incoming Webhook 方言**（URL 直接替换），202 |
| POST | `/api/v1/ingest-dingtalk/{token}` | **钉钉机器人方言**（msgtype/text/markdown 同形载荷），202 |
| POST | `/api/v1/ingest-wecom/{token}` | **企微群机器人方言**（同上），202 |
| POST | `/api/v1/ingest-feishu/{token}` | **飞书机器人方言**（msg_type/text 同形载荷），202 |
| GET/POST | `/api/v1/webhooks` | 出站回调订阅：列表 / 创建（签名密钥仅回显一次） |
| PATCH/DELETE | `/api/v1/webhooks/{id}` | 更新（可轮换密钥）/ 删除 |
| POST | `/api/v1/webhooks/{id}/test` | 发送 `send.test` 事件验证连通性 |
| POST | `/api/v1/webhooks/{id}/rotate-secret` | 轮换签名密钥（新明文仅返回一次） |
| POST | `/api/v1/media` | 上传附件（multipart `file`，≤5MiB），201 |
| GET | `/api/v1/media` / `/api/v1/media/{id}` | 列表 / 下载（attachment + nosniff） |
| DELETE | `/api/v1/media/{id}` | 删除附件 |
| POST | `/api/v1/templates/preview` | `{content, values}` 实时渲染预览（不落库不投递） |
| GET | `/api/v1/templates/{id}/export` | 模板导出 JSON（含 content/variables，前端下载） |
| GET | `/api/v1/templates?scope=market` | 模板市场：全员已发布（public+enabled）模板列表 |
| POST | `/api/v1/templates/import` | 从市场导入（复制到自己名下，重名自动加序号） |
| GET | `/api/v1/tickets` | 告警工单列表（status/source/ingest_id 过滤） |
| GET | `/api/v1/tickets/{id}` | 工单详情 |
| POST | `/api/v1/tickets/{id}/resolve` | 手动关单 |
| GET | `/api/v1/agent/sessions` | agent 会话列表（state/priority/agent 过滤，waiting 即待人工介入） |
| GET | `/api/v1/agent/sessions/{id}` | 会话详情 |
| POST | `/api/v1/agent/sessions/{id}/confirm` | 确认 `{action: approve/deny/done, reason}` |
| GET | `/api/v1/ingest/{token}/agent/ack?session_id=` | **免身份** ack 轮询（hooks 消费；404=会话不存在，ack=null=未确认） |
| GET | `/api/v1/inbox` | 站内收件箱（unread_only/source/priority 过滤 + 分页，带 unread_count） |
| POST | `/api/v1/inbox/read` | `{ids:[...]}` 或 `{all:true}` |
| GET | `/api/v1/inbox/unread_count` | 未读数 |
| GET/POST | `/api/v1/subscribers` | 订阅偏好（upsert；非 admin 仅本人） |
| PATCH/DELETE | `/api/v1/subscribers/{uid}` | 更新/删除 |
| GET/POST | `/api/v1/digests` | digest 配置 CRUD |
| GET/PATCH/DELETE | `/api/v1/digests/{id}` | 详情/更新/删除（owner scope） |
| GET/POST | `/api/v1/apikeys` | API Key 列表 / 创建（明文一次性返回） |
| PATCH/DELETE | `/api/v1/apikeys/{id}` | 名称/配额/启停 / 删除（owner scope） |
| POST | `/api/v1/ext/send/quick` | **X-API-Key** 免模板直发，202 |
| GET | `/api/v1/ext/agent/ack?session_id=` | **X-API-Key** ack 轮询 |
| GET | `/healthz`、`/readyz`、`/metrics` | 存活 / 就绪 / Prometheus |

## 管理台

`make run` 后打开 <http://localhost:8080> —— 通道/接入端点/模板/发送/工单/会话/收件箱/订阅/API 密钥/Digest 全部页面可视化操作；通道表单按 bot manifest 的 config 字段动态渲染（加密字段自动密码框）。身份由 zeus 网关注入；本地直连调试时在「设置」页配置 `X-Auth-User-Id`。

## 告警接入

Alertmanager 配置 webhook_configs 指向接入端点即可：

```bash
# 建接入端点（目标通道 / 规则见 api/openapi 与 spec）
curl -X POST localhost:8080/api/v1/ingests -H 'Content-Type: application/json' -d '{
  "name": "am-prod", "source": "prometheus",
  "config": {"targets": ["<channel-public-id>"],
    "rules": [{"name": "crit", "match": {"severity": ["critical"]},
      "dedup": {"group_by": ["alertname","instance"], "window_seconds": 300},
      "actions": [{"channels": ["<channel-public-id>"]}],
      "escalate": {"after_minutes": 30, "channels": ["<channel-public-id>"], "max_repeats": 3}}]}
}'
# 响应里的 token 拼成 webhook 地址：http://<host>/api/v1/ingest/<token>
```

推入按声明顺序取首条命中规则；未命中回退默认规则（targets + severity_filter + ignore_resolved）。每条 firing 事件按 ingest+fingerprint 建工单，去重窗口内重复只累计抑制数；恢复事件按指纹关单；升级 worker 30s 巡检超期未恢复工单，带 `⏰ [升级提醒 xN]` 前缀重发，限次。

## 集成方接入（API Key）

```bash
# 1. 管理面建 key（明文只在响应里出现一次）
KEY=$(curl -s -X POST localhost:8080/api/v1/apikeys -H 'Content-Type: application/json'   -d '{"name":"ci","rate_limit_per_min":120}' | jq -r '.data.secret')

# 2. 集成方免 JWT 调用（身份即 key 归属人，scope 与登录用户一致）
curl -X POST localhost:8080/api/v1/ext/send/quick   -H "X-API-Key: $KEY" -H 'Content-Type: application/json'   -d '{"channel_id":"<channel-public-id>","content":"build passed"}'
```

无效/停用 key 统一 401；超出 key 配额 429 + Retry-After；agent hooks 可改用 `X-API-Key` 轮询 `/api/v1/ext/agent/ack`。

## Agent 通知闭环

智能体（zcode / cc / codex / kimi / opencode / mimo）经 `source=agent` 的接入端点推事件；带 `session_id` 的事件聚合为会话：

1. `permission_request` / `input_required` → 会话进入 waiting，通知自动追加确认提示行（含会话 public_id），命中规则的 `escalate` 节快照为提醒配置
2. 人工确认：`POST /api/v1/agent/sessions/{id}/confirm`（approve → running；deny → done 可带原因；done → done），ack 即停提醒
3. agent 侧 hooks 发完 waiting 通知后轮询 `GET /api/v1/ingest/{token}/agent/ack?session_id=...`（用已持有的接入 token），`ack != null` 即取回结果写回 agent 终端；404 = 会话不存在，ack=null = 继续等
4. 提醒 worker：waiting + 未 ack + 到期 → `⏰ [提醒 xN] ` 重发最近通知（含提示行），限次；确认或新事件重置

## Bot 插件（WASM）

bot 从第一天就是插件：主二进制不包含任何具体通道代码。

| Bot | Config | 能力 |
|---|---|---|
| `webhook` | `url`, `headers`(json), `secret`(password) | public |
| `feishu_bot` | `webhook_url`, `sign_secret`(password) | public |
| `telegram` | `bot_token`(password), `chat_id` | public |
| `onebot` | `api_base`, `access_token`(password), `target_type`, `target_id` | public, loopback |
| `slack` | `webhook_url` 或 `bot_token`+`channel` | public |
| `discord` | `webhook_url` 或 `bot_token`+`channel_id` | public |
| `dingtalk_bot` | `access_token`, `sign_secret`?, `msg_type`? | public |
| `kook` | `token`, `target_type`, `channel_id`, `msg_type`? | public |
| `qq_official` | `app_id`, `app_secret`, `target_type`, `target_id`, `msg_id`? | public |
| `line` | `channel_access_token`, `target_id` | public |
| `matrix` | `homeserver_url`, `access_token`, `room_id` | public, loopback |
| `mattermost` | `server_url`, `access_token`, `channel_id` | public |
| `satori` | `api_base`, `token`, `channel_id` | public, loopback |
| `wechat_mp` | `app_id`, `app_secret`, `template_id`, `to_user`, `url`? | public |
| `wechat_app` | `corp_id`, `secret`, `agent_id`, `to_user`?, `msg_type`? | public |
| `dingtalk_work` | `app_key`, `app_secret_dt`, `agent_id_dt`, `dept_id`?, `msg_type`? | public |
| `feishu_app` | `app_id`, `app_secret`, `receive_id`, `receive_id_type`?, `msg_type`? | public, card |
| `email` | `smtp_host`, `smtp_port`?, `username`, `password`, `from`, `recipients`, `subject`? | public, private |
| `weixin_claw` | `bot_token`, `to_user_id`, `base_url`? | public, loopback |
| `wecom_bot` | `webhook_url`?, `msg_type`?, `bot_id`?, `bot_secret`?, `ws_url`? | public, loopback |
| `lanxin` | `webhook_url`(含 hook_token, password), `secret`?(加签), `app_token`?(关联应用), `msg_type`? | public |

未迁移：`openclaw` 维持 v1 的本机网关出站语义；入向 `prometheus`/`zeus`/`agent` 由 P1 ingress 解析器承载。

## IM 指令确认（双向 bot）

manifest `capabilities.receive=true` 的 bot 通道会自动启动独占收消息循环（每分钟发现新增/变更通道，配置更新自动重启）。在绑定聊天里回复：

- `ok <会话ID>` / `approve <会话ID>` —— 确认放行（会话回到 running）
- `deny <会话ID> [原因]` —— 拒绝（终态 done，记录原因）
- `done <会话ID>` —— 结束会话

回执经 outbox 发回同一通道；其他消息落站内收件箱。会话 ID 是 agent 通知里的 ULID（26 位）。收消息实例与发送池隔离，错误退避 1s→30s，trap/超时自动重建。

当前可实现 receive 的 bot：`telegram`（getUpdates，仅接受配置 chat_id 的人类文本；**同一 bot_token 只能建一个通道**，Bot API 同时仅允许一个 getUpdates 消费者且需先 `deleteWebhook`）、`matrix`（/sync，首轮跳过 backlog，过滤自身与非文本事件）、`mattermost`（频道 posts 按 create_at 游标轮询，过滤自身/系统消息）、`weixin_claw`（iLink getupdates，首轮跳过 backlog，只接受配置的 to_user_id；逐消息 context_token 经 host 进程内 state KV 桥接给发送池，重启后需等一条新入站消息才能回复）、`slack`（conversations.history 轮询，需 bot_token + `channels:history/groups:history` 权限且机器人已入频道；manifest `receive_required` 保证 webhook-only 通道不启动循环）、`wecom_bot`（AIBot WebSocket 长连接：host 侧 `ws_open/read/write/close`，订阅/心跳/回调，按回调 req_id 回复；需 bot_id+bot_secret，**同一机器人只允许一个 octopus 实例**否则连接互踢）。`openclaw` 仅出站。

- 插件 ABI：`bot_manifest` / `bot_validate` / `bot_send` / `bot_alloc` / `bot_free`，JSON over linear memory；双向 bot 另导出 `bot_receive`（`capabilities.receive=true`，入参 `{timeout_ms,config}`）。
- host imports：`http_request` / `http_response_len` / `http_response_read` / `http_response_close` / `log` / `now_ms`（email 另用 `smtp_request` / `smtp_response_*`）。
- 沙箱：wazero、无 fs/env/socket、512 pages 内存上限、30s 调用超时、8MiB 响应上限、实例池（默认 4）。
- receive：每个通道独占一个实例，循环 `bot_receive`；guest 报错退避 1s→30s，trap/超时销毁重建，指标 `octopus_bot_receive_total{bot,status}`。
- `allow_loopback` 仅对 manifest `network` 含 `loopback` 的插件生效；私网/链路本地/未指定地址一律拒绝。
- 插件源码在 `bots/<name>/main.go`，SDK 在 `sdk/go/botplugin`，host 在 `pkg/botplugin/wasm`；receive 测试 fixture 在 `internal/testkit/fixtures/longpoll`。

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