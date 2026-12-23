#!/usr/bin/env bash
# octopus 端到端演示：一条命令跑通 发送 / 告警接入 / agent 确认 全链路。
#
#   bash demo/demo.sh
#
# 流程（全部走真实 HTTP API + WASM bot 出站）：
#   1. 快速发送   quick send → outbox → webhook bot → 本地接收终端
#   2. 告警接入   Alertmanager 风格 payload → ingest token 入口 → 渲染出站
#   3. agent 确认 agent permission_request → 通知带确认提示行 → HTTP confirm
#      → agent 侧 ack 轮询取回结果
#   4. 模板市场   发布 → 跨用户导入 → 重名序号 → 私有隔离
#   5. 媒体附件   上传 → quick send media_id → webhook 透传 media 字段
set -euo pipefail
cd "$(dirname "$0")/.."

DEMO_HTTP=${DEMO_HTTP:-18080}
DEMO_RECV_PORT=${DEMO_RECV_PORT:-19990}
BASE="http://127.0.0.1:${DEMO_HTTP}"
RECV="http://127.0.0.1:${DEMO_RECV_PORT}"
WORK=$(mktemp -d /tmp/octopus-demo.XXXXXX)
SERVER_PID=""; RECV_PID=""

cinfo() { printf '\033[1;36m▶ %s\033[0m\n' "$*"; }
cok()   { printf '\033[1;32m✓ %s\033[0m\n' "$*"; }
cstep() { printf '\n\033[1;33m━━ %s\033[0m\n' "$*"; }
die()   { printf '\033[1;31m✗ %s\033[0m\n' "$*" >&2; exit 1; }

cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
  [ -n "$RECV_PID" ] && kill "$RECV_PID" 2>/dev/null || true
  rm -rf "$WORK"
}
trap cleanup EXIT

cstep "0. 构建（bot 插件 + 服务端 + 接收终端）"
[ -d plugins/bots ] && [ "$(ls plugins/bots/*.wasm 2>/dev/null | wc -l)" -ge 1 ] || bash script/build_bots.sh >/dev/null
go build -o "$WORK/octopusd" ./cmd/octopusd
go build -o "$WORK/octopus-migrate" ./cmd/octopus-migrate
go build -o "$WORK/receiver" ./demo/receiver
cok "构建完成"

cstep "1. 启动接收终端 + 服务端（SQLite，demo-user 身份）"
# demo 只需要 webhook 一个 bot：单独装载目录，服务端秒起（全量 20 个要编译约 1 分钟）
mkdir -p "$WORK/bots"
cp plugins/bots/webhook.wasm "$WORK/bots/"
mkdir -p "$WORK/etc"
cat > "$WORK/etc/config-demo.yaml" <<EOF
server: {addr: "127.0.0.1:${DEMO_HTTP}"}
database:
  driver: sqlite
  dsn: "file:${WORK}/demo.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
auth: {dev_user_id: "demo-user"}
encryption: {key: "octopus-demo-key"}
bots: {dir: "$WORK/bots", max_instances: 2, memory_pages: 1024, call_timeout: 30s}
outbox: {interval: 500ms, batch_size: 20, max_attempts: 5, stale_after: 5m}
EOF
DEMO_RECV_ADDR=":${DEMO_RECV_PORT}" "$WORK/receiver" > "$WORK/receiver.log" 2>&1 &
RECV_PID=$!
(cd "$WORK" && "$WORK/octopus-migrate" -env demo) >/dev/null 2>&1
(cd "$WORK" && exec "$WORK/octopusd" -env demo) > "$WORK/server.log" 2>&1 &
SERVER_PID=$!
for i in $(seq 1 120); do
  curl -fsS "$BASE/healthz" >/dev/null 2>&1 && break
  [ "$i" = 120 ] && { cat "$WORK/server.log"; die "server failed to start"; }
  sleep 0.5
done
cok "服务端就绪 $BASE"

api()    { curl -fsS -H "X-Auth-User-Id: demo-user" -H 'Content-Type: application/json' "$@"; }
wait_ok() { # wait_ok <desc> <cmd> — 每 200ms 重试直至成功（最多 30s）
  for i in $(seq 1 150); do
    if out=$(eval "$2" 2>/dev/null); then printf '%s' "$out"; return 0; fi
    sleep 0.2
  done
  die "timeout waiting: $1"
}

cstep "2. 建通道 + 模板（webhook → 本地接收终端）"
CHANNEL=$(api -X POST "$BASE/api/v1/channels" -d '{
  "name": "演示终端", "type": "webhook",
  "config": {"url": "'"$RECV"/hook'", "allow_loopback": true}}' | jq -r .data.id)
TEMPLATE=$(api -X POST "$BASE/api/v1/templates" -d '{
  "name": "告警模板", "content": "🚨 {{.alertname}} [{{.severity}}]\n{{.description}}",
  "variables": ["alertname", "severity", "description"]}' | jq -r .data.id)
cok "channel=$CHANNEL template=$TEMPLATE"

cstep "3. 快速发送：quick send → outbox → WASM webhook bot → 接收终端"
JOB=$(api -X POST "$BASE/api/v1/sends/quick" -d '{
  "channel_id": "'"$CHANNEL"'",
  "content": "hello octopus 🐙"}' | jq -r .data.id)
STATUS=""
for i in $(seq 1 150); do
  STATUS=$(api "$BASE/api/v1/sends/$JOB" | jq -r .data.status)
  [ "$STATUS" = "succeeded" ] && break
  if [ "$STATUS" = "failed" ]; then
    api "$BASE/api/v1/sends/$JOB" | jq -c .data
    die "quick send failed"
  fi
  sleep 0.2
done
[ "$STATUS" = "succeeded" ] || die "quick send stuck in $STATUS"
cok "send job: pending → succeeded（接收终端已收到 hello octopus 🐙）"

cstep "4. 告警接入：Alertmanager payload → ingest token 入口 → 渲染 + 去重 + 工单"
ING=$(api -X POST "$BASE/api/v1/ingests" -d '{
  "name": "演示告警", "source": "prometheus",
  "config": {"targets": ["'"$CHANNEL"'"],
             "rules": [{"name": "告警去重", "match": {},
                        "actions": [{"channels": ["'"$CHANNEL"'"]}],
                        "dedup": {"group_by": ["alertname"], "window_seconds": 300}}]}}')
PROM_TOKEN=$(jq -r .data.token <<<"$ING")
PAYLOAD='{
  "status": "firing",
  "commonLabels": {"alertname": "HighCPU", "severity": "critical", "instance": "demo-1"},
  "commonAnnotations": {"description": "CPU > 90% 持续 5 分钟"},
  "alerts": [{"status": "firing", "labels": {"alertname": "HighCPU"}}]}'
api -X POST "$BASE/api/v1/ingest/$PROM_TOKEN" -d "$PAYLOAD" >/dev/null
wait_ok "alert delivery" "grep -q HighCPU '$WORK/receiver.log'"
sleep 0.5
# 300s 去重窗口内的第二条：抑制，不重复投递
api -X POST "$BASE/api/v1/ingest/$PROM_TOKEN" -d "$PAYLOAD" >/dev/null
sleep 0.5
TICKET=$(api "$BASE/api/v1/tickets" | jq -c '.data.items[0] | {status, suppressed: .suppressed_count}')
cok "第一条已渲染投递（🚨 HighCPU [critical]）；第二条被去重抑制；工单 $TICKET"

cstep "5. agent 确认闭环：permission_request → 通知带提示行 → confirm → ack 回传"
ING2=$(api -X POST "$BASE/api/v1/ingests" -d '{
  "name": "演示 agent", "source": "agent",
  "config": {"targets": ["'"$CHANNEL"'"]}}')
AGENT_TOKEN=$(jq -r .data.token <<<"$ING2")
api -X POST "$BASE/api/v1/ingest/$AGENT_TOKEN" -d '{
  "source": "agent", "agent": "zcode", "event": "permission_request",
  "session_id": "demo-session-1", "title": "需要授权",
  "message": "zcode 请求执行 rm -rf /tmp/build"}' >/dev/null
SESSION=$(wait_ok "agent session" "api '$BASE/api/v1/agent/sessions' | jq -re '.data.items[0].id'")
STATE=$(api "$BASE/api/v1/agent/sessions/$SESSION" | jq -r .data.state)
[ "$STATE" = "waiting_permission" ] || die "session state=$STATE"
# outbox 异步投递：确认提示行通知真正落到终端后才继续（避免只验会话不验投递）
wait_ok "agent notification with confirm hint" "grep -q '待人工确认' '$WORK/receiver.log'"
cok "会话 $SESSION 进入 waiting_permission（通知已带「回复 ok <ID> 确认」提示行）"
api -X POST "$BASE/api/v1/agent/sessions/$SESSION/confirm" -d '{"action": "approve"}' >/dev/null
ACK=$(wait_ok "agent ack" "api '$BASE/api/v1/ingest/$AGENT_TOKEN/agent/ack?session_id=demo-session-1' | jq -ce '.data.ack.action'")
cok "agent 侧 ack 轮询取回：action=$(jq -r . <<<"$ACK")"

cstep "6. 模板市场 + 媒体附件（Phase 3）"
# 6a. 发布模板到市场 → 另一身份导入（重名自动加序号）
MKT=$(api -X POST "$BASE/api/v1/templates" -d '{
  "name": "市场模板", "content": "📢 {{.title}}", "variables": ["title"]}' | jq -r .data.id)
api -X PATCH "$BASE/api/v1/templates/$MKT" -d '{"visibility": "public"}' >/dev/null
IMPORTED=$(curl -fsS -H "X-Auth-User-Id: other-user" -H 'Content-Type: application/json' \
  -X POST "$BASE/api/v1/templates/import" -d '{"template_id": "'"$MKT"'"}')
jq -re '.data.owner_id == "other-user" and .data.name == "市场模板"' <<<"$IMPORTED" >/dev/null \
  || die "market import mismatch: $IMPORTED"
# 再导入同名 → 自动序号
AGAIN=$(curl -fsS -H "X-Auth-User-Id: other-user" -H 'Content-Type: application/json' \
  -X POST "$BASE/api/v1/templates/import" -d '{"template_id": "'"$MKT"'"}')
jq -re '.data.name == "市场模板 (2)"' <<<"$AGAIN" >/dev/null || die "dup suffix failed: $AGAIN"
# 私有模板对他人不可导入（404）
PRIV=$(api -X POST "$BASE/api/v1/templates" -d '{"name": "私有模板", "content": "x"}' | jq -r .data.id)
CODE=$(curl -s -o /dev/null -w "%{http_code}" -H "X-Auth-User-Id: other-user" \
  -H 'Content-Type: application/json' -X POST "$BASE/api/v1/templates/import" \
  -d '{"template_id": "'"$PRIV"'"}')
[ "$CODE" = "404" ] || die "private import should 404, got $CODE"
cok "市场发布 → 跨用户导入 → 重名序号 → 私有隔离 404"

# 6b. 媒体附件：上传 → quick send 带 media_id → webhook 透传 media 字段
printf 'octopus-demo-attachment' > "$WORK/attach.txt"
# 注意不能走 api()：它硬带 Content-Type: application/json，与 -F multipart 冲突
MEDIA=$(curl -fsS -H "X-Auth-User-Id: demo-user" -F "file=@$WORK/attach.txt;type=text/plain" \
  "$BASE/api/v1/media" | jq -r .data.id)
JOB3=$(api -X POST "$BASE/api/v1/sends/quick" -d '{
  "channel_id": "'"$CHANNEL"'",
  "content": "带附件的演示消息",
  "media_id": "'"$MEDIA"'"}' | jq -r .data.id)
for i in $(seq 1 150); do
  STATUS=$(api "$BASE/api/v1/sends/$JOB3" | jq -r .data.status)
  [ "$STATUS" = "succeeded" ] && break
  [ "$STATUS" = "failed" ] && { api "$BASE/api/v1/sends/$JOB3" | jq -c .data; die "media send failed"; }
  sleep 0.2
done
[ "$STATUS" = "succeeded" ] || die "media send stuck in $STATUS"
wait_ok "media passthrough at receiver" "grep -q 'b2N0b3B1cy1kZW1vLWF0dGFjaG1lbnQ' '$WORK/receiver.log'"
cok "附件上传 → 投递 → 接收终端收到 media 字段（filename/base64 透传）"

cstep "7. 接收终端收到的全部消息（webhook bot 投递）"
cat "$WORK/receiver.log"
cstep "完成 🎉  接入地址示例：POST $BASE/api/v1/ingest/<token>（免身份，token 即凭证）"
