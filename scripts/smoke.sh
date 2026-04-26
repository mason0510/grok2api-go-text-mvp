#!/bin/sh
# Go 文本 MVP 烟雾测试脚本
# 用途：验证健康检查、文本接口、视频接口、鉴权回归与 paid/super 调度边界

set -eu

BASE_URL="${BASE_URL:-http://127.0.0.1:18035}"
API_KEY="${API_KEY:-}"

if [ -z "$API_KEY" ]; then
  echo "错误：请先设置 API_KEY"
  echo "示例：API_KEY=local-go-mvp-key sh ./scripts/smoke.sh"
  exit 1
fi

echo "== 1. /healthz =="
curl -fsS "$BASE_URL/healthz"
printf '\n\n'

echo "== 2. /readyz =="
curl -fsS "$BASE_URL/readyz"
printf '\n\n'

echo "== 3. /v1/models =="
curl -fsS "$BASE_URL/v1/models" \
  -H "Authorization: Bearer $API_KEY" | head -c 500
printf '\n\n'

echo "== 4. 非流式 chat =="
curl -fsS "$BASE_URL/v1/chat/completions" \
  -H "Authorization: Bearer $API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{"model":"grok-4.1-fast","messages":[{"role":"user","content":"回一个字：好"}],"stream":false}' \
  | head -c 500
printf '\n\n'

echo "== 5. 流式 chat =="
curl -N -sS "$BASE_URL/v1/chat/completions" \
  -H "Authorization: Bearer $API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{"model":"grok-4.1-fast","messages":[{"role":"user","content":"输出 1 到 3"}],"stream":true}' \
  | head -n 12
printf '\n'

echo "== 6. /v1/responses =="
curl -fsS "$BASE_URL/v1/responses" \
  -H "Authorization: Bearer $API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{"model":"grok-4.1-fast","input":"回一个字：好"}' \
  | head -c 500
printf '\n\n'

echo "== 7. 401 回归 =="
curl -sS -i "$BASE_URL/v1/models" | sed -n '1,12p'
printf '\n'

echo "== 8. 视频接口 paid/super 选号回归 =="
curl -sS -i "$BASE_URL/v1/videos" \
  -H "Authorization: Bearer $API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{"prompt":"烟雾测试：一只橘猫坐在发光服务器前，镜头轻微推进","model":"grok-imagine-1.0-video","seconds":6,"quality":"standard"}' \
  | sed -n '1,20p'
printf '\n'

echo "烟雾测试完成"
