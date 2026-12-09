# octopus-v2 P4 Plan — Integration Surface

> **For agentic workers:** superpowers:executing-plans。每 task 结束 `go test ./...` 全绿并 commit。

**Spec:** `docs/superpowers/specs/2026-12-09-octopus-v2-p4-ext-design.md`

## Task 1: apikey 模块核心

- domain：`APIKey`；`GenerateKey()`（ok_+32hex）+ `HashKey`（sha256 hex）+ `ValidateWindow`-free；errors。
- port：`Repository{Create/Update/GetByPublicID/GetByID/FindByPrefix/List/Delete/TouchLastUsed}`。
- mysql：表 + 迁移 `20261209_09_apikey`；migrations.All() +=。
- app：`Create`（返回明文一次）/`List`/`Update`（owner scope）/`Delete`/`Authenticate(rawKey) → (ownerID, publicID, ratePerMin, error)`（prefix 定位 + hmac.Equal 全量哈希 + enabled 校验）/`TouchKey`（60s 进程内节流 + 同步 UPDATE）。
- 测试：hash 稳定、Authenticate 有效/无效/停用/错前缀、owner scope、TouchKey 节流。

## Task 2: APIKeyAuth 中间件 + 管理 HTTP

- `transport/middleware`：剥 X-Auth-* → 取凭证 → Authenticate → keyedlimiter(per-key, burst 10) → c.Set identity（auth.Identity{UserID: owner}）→ TouchKey。
- auth.go skip 前缀 += `/api/v1/ext/`。
- `transport/http`：管理面 CRUD（非 admin 仅本人；POST 响应含明文）。
- 测试：中间件 401/429/身份注入/头清场、CRUD scope、明文只出现一次。

## Task 3: ext 模块 + main 装配

- `internal/modules/ext/transport/http`：`POST /api/v1/ext/send/quick`（deliveryapp.QuickEnqueue）、`GET /api/v1/ext/agent/ack`（agentapp.LookupAck）；每路由挂 APIKeyAuth。
- main：apikey repo/app/middleware/管理 handler、ext handler、auth skip。
- 测试：ext quick 202/401、ext ack 三态。

## Task 4: E2E + final verify

- `tests/e2e/ext_test.go`：建 key → ext/quick → worker tick 成功 → 错 key 401 → 停用 401 → burst 429 → 改配额后恢复。
- README/AGENTS；`gofmt`/vet/`go test -race ./...`/staticcheck/govulncheck；逐 task commit；memory 更新。
