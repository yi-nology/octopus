# octopus-v2 P7 Spec — Application Message Bots（token 缓存类）

P6 之后的第四批 parity：`wechat_mp` / `wechat_app` / `dingtalk_work` / `feishu_app`。
全部 HTTP 出站 + access_token 两跳，可在当前 WASI ABI 内实现。

## 1. 协议（与 v1 适配器对齐）

| Bot | Token 获取 | 发送 | 业务失败判定 |
|---|---|---|---|
| `wechat_mp` | GET `api.weixin.qq.com/cgi-bin/token?grant_type=client_credential&appid=&secret=` | POST `cgi-bin/message/template/send?access_token=` | `errcode!=0` |
| `wechat_app` | GET `qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=&corpsecret=` | POST `cgi-bin/message/send?access_token=`（touser+msgtype text/markdown+agent_id） | `errcode!=0` |
| `dingtalk_work` | POST `oapi.dingtalk.com/gettoken` {appkey,appsecret} | POST `topapi/message/corpconversation/asyncsend_v2?access_token=`（agent_id+userid_list `@all` 或 dept_id_list+msg） | `errcode!=0` |
| `feishu_app` | POST `open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal` {app_id,app_secret} | POST `open-apis/im/v1/messages?receive_id_type={type}`（Bearer tenant token；receive_id+msg_type+content JSON string；interactive 卡片 JSON 透传） | HTTP 非 2xx 或 code!=0 |

- token 缓存：**实例内** mutex + 过期时间戳（响应 `expires_in` 提前 300s 失效）；实例池每实例独立缓存，正确性不受影响
- 获取 token 的 expires_in 解析失败时按 7200s 兜底

## 2. 明确不做（后续批次）

- `email`：guest 无 socket host import（需扩 `smtp_request` ABI）
- `wecom_bot` / `weixin_claw` / `openclaw`：双向长连接（需 receive ABI）
- IM 指令确认：依赖 receive ABI

## 3. 验收

1. 全量门禁全绿；`build_bots.sh` 产 17 个 .wasm；CI 计数 17。
2. 每个 bot 原生单测：token 获取+发送两跳（httptest+URL 注入变体）或校验/缓存钉子。
3. loadall 测试计数更新为 17。
