# octopus-v2 P3 Plan — Inbox & Subscribers

> **For agentic workers:** superpowers:executing-plans。每 task 结束 `go test ./...` 全绿并 commit。

**Spec:** `docs/superpowers/specs/2026-12-09-octopus-v2-p3-inbox-design.md`

## Task 1: subscriber 模块

- domain：`Preference{UID, Channels, Sources, QuietStartMin, QuietEndMin, Enabled, ...}`；`InQuietWindow(pref, now)`（跨午夜；start==end 未启用；urgent 由调用方判断）。
- port：`PreferenceRepository{Upsert/GetByUID/Delete/List/AllEnabled}`；`Preference` 校验（窗口 0..1440）。
- mysql：`subscribers` 表 + 迁移 `20261209_06_subscriber`；migrations.All() +=。
- app：`Upsert/Get/Delete/List/Resolve`（Resolve = P3 spec 语义：启用→来源过滤→免打扰（urgent 直通）→通道去重）。
- HTTP：`/api/v1/subscribers` GET/POST、`/{uid}` PATCH/DELETE（非 admin 仅本人；POST upsert 到 X-Auth uid）。
- 测试：窗口三态、Resolve 过滤矩阵、scope。

## Task 2: ingress 订阅人解析

- `domain.RuleAction` += `Subscribers []string`；`ValidateConfig` 无新增强校验。
- `ingress/port` += `SubscriberResolver`；app `WithSubscriberResolver`；rulePipeline 动作通道 = 合并去重（resolver nil 时 subscribers 动作跳过）。
- ingress app 测试补：subscribers 与 channels 合并、未知订阅人静默。

## Task 3: inbox 模块

- domain：`Item`；port：`ItemRepository{Create/List/Read(ids/all)/UnreadCount/Undigested(cutoff, limit)}`；mysql 表 + 迁移 `20261209_07_inbox`。
- app：`Record`（hook 实现）、`List/Read/UnreadCount`。
- ingress `WithInboxRecorder` + 两条管线 delivered>0 后调用；`IngestResult` 不变。
- HTTP：`/api/v1/inbox` list、`/read`、`/unread_count`。
- 测试：过滤/分页/unreadCount、read ids/all、Record 仅投递成功写入（管线测试）。

## Task 4: digest

- inbox 模块内：`DigestConfig` domain/port/mysql（表 `digest_configs` + 迁移 `20261209_08_digest`）。
- app：digest config CRUD + `DigestTick(ctx, now)`：到期 config → Undigested(cutoff) → 渲染（绑定模板 RenderByID / 默认摘要文本）→ QuickEnqueue → 标记 digested + 推进 last_digest_at；空跑跳过。
- HTTP：`/api/v1/digests` CRUD。
- worker：`DigestWorker`（hourly tick）。
- 测试：到期判定、聚合上限 50+N、失败不标记、空跑。

## Task 5: main 装配 + E2E

- main：subscriber/inbox app+handler、resolver/recorder 接线、digest worker。
- `tests/e2e/inbox_test.go`：ingest（规则 subscribers+channels）→ 出站 + inbox 行 → unread/read → 免打扰语义（fake clock 不便注入则用单元覆盖）→ digest tick 聚合发送+标记。
- OpenAPI/README/AGENTS 增补。

## Task 6: final verify

- gofmt/vet/`go test -race ./...`/staticcheck/govulncheck；逐 task commit；memory 更新。
