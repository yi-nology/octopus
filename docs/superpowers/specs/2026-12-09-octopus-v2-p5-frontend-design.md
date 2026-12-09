# octopus-v2 P5 Spec — Admin Frontend

Vue 3 + TypeScript + Vite 管理台，构建产物 `go:embed` 进 `octopusd`，SPA history 回退。

## 1. Scope

**做**：
- 脚手架：Vite + Vue 3 + TS + vue-router；pnpm（本机无 npm，CI 用 pnpm）；轻量自写 CSS（不引 Tailwind，控制依赖面）
- API client：统一 `{data,error,request_id}` 包络解包、错误 toast、`X-Auth-User-Id` 身份头（开发态从 localStorage 读取，可设置）；分页参数统一
- 页面：
  - **Dashboard**：bots 数 / 通道数 / 工单 firing 数 / inbox 未读数 汇总 + 快捷入口
  - **Bots**：manifest 列表（只读，capabilities/config 字段展开）
  - **Channels**：列表（type/status 过滤+分页）、新建/编辑（**按 bot manifest config 字段动态渲染表单**：string/password/json/number/boolean/select）、test、archive；接入端点与 digest/API key 独立页
  - **Ingests**：列表（含接入地址一键复制）、新建（source 选择 + targets 多选通道 + 规则 JSON 编辑器）、rotate-token、archive
  - **Templates**：列表、新建/编辑（content 编辑器 + variables 标签输入）、archive
  - **Sends**：快捷发送（channel/template/variables）、job 列表（status 过滤+分页）+ 详情抽屉（attempts）
  - **Tickets**：列表（status/source 过滤）、手动 resolve
  - **Sessions**：列表（state/priority/agent 过滤，waiting 高亮）、confirm（approve/deny 带原因/done）
  - **Inbox**：列表（unreadOnly/source 过滤）、单条/全部已读、未读徽标
  - **Subscribers**：本人偏好表单（channels 多选、sources、免打扰时段、启停）；admin 可见全量列表
  - **API Keys**：列表（prefix/last_used）、创建（**明文一次性展示+复制**）、启停/删除
  - **Digests**：CRUD（绑定通道/模板/窗口小时）
- **后端补口**：`GET /api/v1/sends`（job 列表，owner scope + status 过滤 + 分页）——Sends 页必需，此前只有单查
- **SPA 托管**：`web/` 产物 `go:embed`，非 `/api` `/healthz` `/readyz` `/metrics` 路径 NoRoute → index.html；产物不入库（.gitignore `web/dist`，CI/本地构建后 embed）

**不做**：登录页（身份由 zeus 网关注入，开发态用身份头）；组件库；i18n。

## 2. 契约对齐

- 所有响应包络 `{data,error,request_id}`；error.code → 中文提示映射（channel_name_conflict→名称已存在等）
- 列表统一 `items + pagination{page,page_size,total}`（inbox 额外 `unread_count`）
- ULID 路径参数；时间 RFC3339 → 本地格式化

## 3. 验收

1. `pnpm build` 产物进 `web/dist`；`octopusd` 启动后 `GET /` 返回首页，深链 `/inbox` 刷新可回退
2. 全后端门禁全绿；`go vet` 不回退
3. 本地冒烟：起服 → curl `/` 200 HTML、`/assets/*` 200、未知路径回退 index
