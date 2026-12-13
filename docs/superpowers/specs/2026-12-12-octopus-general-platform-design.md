# octopus Spec — 通用消息通知平台演进（2026-12-12 起）

参考同类项目（Austin / Novu / ntfy / PrometheusAlert / Keep / message-pusher，
见 `reference-similar-projects` 调研）后的演进路线。目标：从「告警扇出 + 模板发送」
升级为**任意事件可推、任意生态可接、任意节奏可发**的通用通知平台。

## 差距分析（octopus 现状 vs 通用平台）

| 能力 | 现状 | 通用平台需要 | 结论 |
|---|---|---|---|
| 触发源 | prometheus/zeus/agent 三类解析器 | 任意事件 + 任意客户端 | 缺 generic 与协议方言 |
| 协议兼容 | 仅自有 JSON | ntfy / Slack webhook 等既有生态零改造接入 | 缺（深度集成点） |
| 定时发送 | 无（v1 外挂 zeus task） | 内置 cron/周期任务 | **Phase 2** |
| 出站回调 | 无 | 投递结果 webhook（成功/失败回调集成方） | **Phase 2** |
| 编排 | first-match 规则 + dedup/escalate | 足够（对标 Novu workflow 的常用面） | ✅ 已有 |
| 偏好/digest | subscribers + quiet window + digest | 足够 | ✅ 已有 |
| 双向确认 | IM ok/deny/done + ack 轮询 | 超越同类（agent-notify 仅单向） | ✅ 已有 |
| 可靠投递 | outbox/重试/熔断/限流/幂等 | 超越同类 | ✅ 已有 |

## Phase 1（本轮已落地）：通用事件 + 协议方言入站

1. **`generic` 事件源**：任意 JSON 对象或纯文本 → 统一 Event。
   - JSON：`title/subject/name`、`message/body/description/text`、`status`
     （resolved/ok/success/closed/recovered → 恢复）、`severity`
     （critical|warning|info，error→warning、crit→critical 归一化）、
     `labels{}`、`vars{}`，顶层标量字段全部扁平进 vars（模板/expr 可用）；
   - 纯文本：首行做 title、全文做 message；
   - 指纹 = sha256(title,message,labels)（键序无关，去重窗口可用）。
2. **ntfy 方言**：`PUT|POST /api/v1/ingest-ntfy/<token>`
   - 客户端把 base-url 配成该前缀、topic 配成 token，即用原生 ntfy 客户端/SDK；
   - 头 `Title/X-Title`、`Priority/X-Priority`（5→critical、4→warning）、
     `Tags/X-Tags`（rotating_light/fire→critical 覆盖）、`Click`；
   - 体：纯文本 或 ntfy JSON 发布格式（`{title,message,priority,tags,status}`）。
3. **Slack 方言**：`POST /api/v1/ingest-slack/<token>`
   - Incoming Webhook 载荷 `{"text","username","channel"}`，blocks-only 抽取文本块。
4. **管线归一**：`HandleIngest`（解析）与 `HandleEvent`（方言翻译后）共用同一
   `handleEvent`（规则/去重/工单/会话/收件箱/模板覆盖全一致）。
5. **深测修复（同轮）**：
   - 静态资源（`/`、`/assets/*`、`/openapi.yaml`）不再被全局鉴权拦截
     （standalone 部署管理台 401 的问题；数据面全部在 `/api/*` 各自强制身份）；
   - 未知 `/api/*` 路径回统一 JSON 包络 404（原为纯文本）；
   - auth skip 前缀用 `/api/v1/ingest/` + `/api/v1/ingest-`（**不能**用
     `/api/v1/ingest`——会吞掉 `/api/v1/ingests` 管理面，已加回归测试）。

## Phase 2

1. ~~**内置 cron 定时通知**~~ —— **已评估并移出范围（2026-12-12）**，理由：
   - **调度已有出口**：`generic` 事件源让任意调度器（zeus task、crontab、
     GitHub Actions、k8s CronJob）`POST /api/v1/ingest/{token}` 即可触发完整
     通知管线（模板/规则/去重/投递），"定时"是调度器的事，通知平台只管"到点发什么"；
   - **周期聚合已内置**：digest worker（hourly）覆盖最常见的定时通知形态；
   - **架构延续 v1 的刻意决策**：调度委托 zeus task（cron+重试+失败告警闭环），
     octopus 内置第二套调度器 = 两处维护排期、时区/DST/错过补偿/多实例抢占
     全部翻倍，且与 zeus 的失败告警闭环重复；
   - 结论：**不内置 cron**；文档化"bring-your-own scheduler"模式，真实需求出现
     再评估（届时也应先做成 ingest 的轻量封装而非独立调度引擎）。
2. **出站事件 webhook**：投递终态（succeeded/failed）POST 到集成方回调 URL
   （HMAC-SHA256 签名 + 重试语义），让 octopus 反向集成 CI/工单系统。
3. 方言扩展：飞书/钉钉/企微群机器人入站方言（大量国产工具按这三种 webhook 推送）。

## Phase 3（2026-12-12 部分落地）

- ✅ **媒体附件 MVP**：`media_assets` BLOB 表（≤5MiB，owner scope）+ 上传/下载/
  列表/删除；`sends`/`sends/quick` 带 `media_id` → payload metadata base64 →
  WASM 出站；参考实现 telegram `sendPhoto`（手工 multipart）与钉钉 image
  （base64+md5）；前端 Sends 页附件上传/选择；下载 attachment+nosniff、
  html/svg 强制 octet-stream；Hertz 请求体上限提至 8MiB。
- ✅ **模板预览 API**：`POST /api/v1/templates/preview`（不落库不投递；
  纯 text/template 无 FuncMap + missingkey=error，任意登录用户安全）+
  模板编辑器预览面板。
- ✅ **同批追加**：企微群机器人图片 media（base64+md5）、飞书应用图片 media
  （素材上传 → image_key）、ntfy Actions（http/view → 正文可点行 +
  `vars.actions`）、模板导出/导入（export 下载 + create 回填，重名 409）。
- ✅ **同批再追加（Phase 3 收官）**：slack media（getUploadURLExternal 三步上传 +
  completeUploadExternal 分享，webhook-only 报错）、discord media（payload_json+
  files[0] multipart，webhook/bot 双模式）、**模板市场**（visibility 列 + 发布开关 +
  market 列表 + import 复制导入 + 私有隔离 404 + 重名自动序号 + 前端市场卡片）。
- Phase 3 全部落地，无剩余项；后续演进按新需求增量设计。

## 验收（Phase 1）

1. 全量门禁全绿（race/vet/staticcheck/govulncheck/gitleaks）。
2. E2E：generic JSON/plain text → 202 + delivered；ntfy PUT 头+文本、JSON 发布、
   空消息 400；slack text/blocks/空 400；方言与管理面鉴权回归（401 对照）。
3. 静态资源免身份、未知 API 路径包络 404（spa_test 固定）。
