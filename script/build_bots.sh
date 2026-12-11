#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p plugins/bots
for bot in webhook feishu_bot telegram onebot slack discord dingtalk_bot kook qq_official line matrix mattermost satori wechat_mp wechat_app dingtalk_work feishu_app email weixin_claw wecom_bot lanxin; do
  GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 \
    go build -buildmode=c-shared -trimpath -ldflags="-s -w" \
    -o "plugins/bots/${bot}.wasm" "./bots/${bot}"
done
ls -lh plugins/bots/*.wasm