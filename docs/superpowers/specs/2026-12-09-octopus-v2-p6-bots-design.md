# octopus-v2 P6 Spec — Adapter Parity（HTTP 出站 bot 批次）

延续 P0–P5。P6 把 v1 剩余通道中的 **HTTP 出站型** bot 迁成 WASM 插件（复用 P2 SDK，每个 bot 一个 `package main`）。

## 1. 本批次（9 个）

| Bot | Config | 协议要点 |
|---|---|---|
| `slack` | `webhook_url` 或 `bot_token`+`channel` | webhook POST / chat.postMessage（Bearer） |
| `discord` | `webhook_url` 或 `bot_token`+`channel_id` | webhook（204=成功）/ `POST /channels/{id}/messages`（Bot token） |
| `dingtalk_bot` | `access_token`, `sign_secret`?, `msg_type`? | `https://oapi.dingtalk.com/robot/send`；加签 = HMAC-SHA256(key=secret, data=timestamp+"\n"+secret)→base64 追加 URL；markdown/text JSON 透传 |
| `kook` | `token`, `target_type`, `channel_id`, `msg_type`? | `message/create`（group）/ `direct-message/create`（person）；`type` 1 text / 9 kmarkdown；业务码 `code!=0` 判失败 |
| `qq_official` | `app_id`, `app_secret`, `target_type`, `target_id`, `msg_id`? | 先 `getAppAccessToken`（appId+clientSecret）→ send；channel 走 `/channels/{id}/messages` + `X-Union-Appid`；group/c2c 走 v2 接口带 `msg_seq`（实例内原子自增） |
| `line` | `channel_access_token`, `target_id` | `POST /v2/bot/message/push`，messages[{type:text,text}] |
| `matrix` | `homeserver_url`, `access_token`, `room_id` | txnId=UnixNano，`send/m.room.message`，m.text（与 v1 一致用 POST） |
| `mattermost` | `server_url`, `access_token`, `channel_id` | `POST /api/v4/posts` |
| `satori` | `api_base`, `token`, `channel_id` | `{base}/message.create`，Bearer |

新建后共 **13 个 WASM bot**；前端通道类型由 manifest 驱动自动出现。

## 2. 明确不做（P7，写明原因）

- `email`（SMTP）：guest 无 socket host import，TCP/SMTP 无法在当前 ABI 内实现；如需支持须扩 `smtp_request` host import（安全面另评）
- `wecom_bot`（WS 双向）、`weixin_claw`（长轮询双向）、`openclaw`（本地网关长连接）：双向/长连接类，依赖 receive ABI（P6 后续批次）
- `wechat_mp` / `wechat_app` / `dingtalk_work` / `feishu_app`：token 缓存类应用消息，单独批次（协议面大：模板 ID、touser 语义）
- 入向 `prometheus` / `zeus` / `agent`：v2 已由 P1 ingress host 侧解析器承载（非 bot）

## 3. 验收

1. 全量门禁全绿；`script/build_bots.sh` 产 13 个 .wasm；CI 计数断言更新。
2. 每个 bot 原生单测（httptest 或 SDK native HTTPDo）覆盖发送路径 + 配置校验。
3. E2E：discord（双模式之一）走完整 ingest→outbox→WASM 出站链路。
