# Contributing

## Requirements

- Go 1.27+（本仓 `go.mod` 为准）
- Node.js 22+ 与 pnpm 11（前端）
- 本机需要 Go 工具链交叉编译 wasm（`GOOS=wasip1`），无需额外安装
- 可选：Docker（镜像构建）

## 本地开发

```bash
make bots      # 构建 20 个 WASM bot（plugins/bots/*.wasm，不入库）
make frontend  # pnpm install + build → web/dist（不入库）
make run       # migrate + :8080（SQLite，dev_user 身份）
```

本地起服后 `http://localhost:8080` 即管理台；`etc/config-local.yaml` 的
`auth.dev_user_id` 提供开发态身份（生产由网关注入 `X-Auth-*` 头）。
配置均位于 `etc/config-{env}.yaml`，用 `-env` 选择；环境变量经 oekit `env` tag +
`ApplyEnvOverlay` 覆盖 YAML

> **TypeScript 钉 `~6.0.3`（2026-12-25 实测）**：TS 7.1.2 尚不可用——`vue-tsc 3.4.4`
> 加载 `typescript/lib/tsc` 子路径，TS 7 不再导出该子路径，`pnpm build` 直接报
> `ERR_PACKAGE_PATH_NOT_EXPORTED`。升级 TS 前先确认 vue-tsc 已支持 TS 7（本地实测
> `pnpm build` 通过再改 pin）。

## 提交前

```bash
make lint        # go vet + staticcheck + govulncheck
make test        # go test ./...
make test-race   # 与 CI 相同：go test -race ./...
gitleaks detect --source . --log-opts=--all --redact --no-banner
```

前端改动需要本地 `make frontend` 后再跑 `make build`（产物不入库）。

## 约定

- 业务逻辑在各模块 `app/` 层；模块间只经由 `port` 接口与对方 app 交互。
- **新增模块迁移必须与模块同一提交登记 `migrations/all.go`**（历史上漏过三次，
  症状是 "no such table"）。
- bot 插件只依赖 `sdk/go/botplugin`，绝不 import `internal/...`；
  新通道类型 = 新 `bots/<name>` 插件，核心零 switch。
- 通道敏感字段必须登记在 manifest `secret_fields`（加密存储 + 掩码回显）。
- 永远不要提交真实 token、webhook URL、私钥或环境特定主机名；一律用占位符
  与环境变量。gitleaks 全历史扫描是 CI 门禁。
- 行为变化必须带测试；`go test -race ./...` 必须通过。
