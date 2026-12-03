#!/usr/bin/env bash
# 端到端冒烟：临时数据目录 + 临时端口，验证「能启动、能自检、能优雅退出」。
# 用法：bash scripts/smoke.sh   （需先 make build）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PORT="${SMOKE_PORT:-18913}"
TMP="$(mktemp -d)"
PID=""

cleanup() {
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

if [ ! -x "$ROOT/bin/medcare" ]; then
  echo "✗ 未找到 bin/medcare，请先执行 make build" >&2
  exit 1
fi

echo "→ 启动实例（端口 $PORT，数据目录 $TMP）"
"$ROOT/bin/medcare" -data-dir "$TMP" -web-dir "$ROOT/web/dist" -port "$PORT" \
  >"$TMP/server.log" 2>&1 &
PID=$!

echo "→ 等待健康检查"
ok=0
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:$PORT/api/health" >/dev/null 2>&1; then
    ok=1
    break
  fi
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "✗ 进程已退出，日志：" >&2
    cat "$TMP/server.log" >&2
    exit 1
  fi
  sleep 0.25
done
[ "$ok" = "1" ] || { echo "✗ 健康检查超时" >&2; cat "$TMP/server.log" >&2; exit 1; }

echo "→ 校验 /api/health"
curl -fsS "http://127.0.0.1:$PORT/api/health" | grep -q '"status":"ok"' \
  || { echo "✗ health 返回异常" >&2; exit 1; }

echo "→ 校验 /api/version"
curl -fsS "http://127.0.0.1:$PORT/api/version" | grep -q '"name":"medcare-lite"' \
  || { echo "✗ version 返回异常" >&2; exit 1; }

echo "→ 校验未实现接口返回 JSON 而非 HTML"
code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/api/nope")
[ "$code" = "501" ] || { echo "✗ 未实现接口状态码 = $code, 期望 501" >&2; exit 1; }

echo "→ 校验受保护接口未登录时返回 401"
code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/api/medicines")
[ "$code" = "401" ] || { echo "✗ 未登录访问药品列表 = $code, 期望 401" >&2; exit 1; }

echo "→ 校验数据库已建表"
[ -f "$TMP/medcare.db" ] || { echo "✗ 未生成 medcare.db" >&2; exit 1; }

echo "→ 校验首次启动打印了初始账号"
grep -q "首次启动，已创建账号" "$TMP/server.log" \
  || { echo "✗ 未打印初始账号" >&2; cat "$TMP/server.log" >&2; exit 1; }

echo "→ 校验优雅退出"
kill -TERM "$PID"
wait "$PID" 2>/dev/null || true
PID=""
grep -q "开始优雅关闭" "$TMP/server.log" \
  || { echo "✗ 未走优雅关闭" >&2; cat "$TMP/server.log" >&2; exit 1; }

echo "✓ 冒烟通过"
