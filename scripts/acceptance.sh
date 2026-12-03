#!/usr/bin/env bash
# 端到端验收：登录 → 建药 → 入库 2 盒 × 24 粒 → 建计划 → 打卡 → 撤销
# 期望：库存 48 → 47 → 48
# 用法：bash scripts/acceptance.sh（需先 make build）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PORT="${ACCEPT_PORT:-18914}"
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

# jqget <路径>：从 stdin 读 JSON，按 a.b.0.c 取值（不依赖 jq）
jqget() {
  node -e '
    let d="";
    process.stdin.on("data",c=>d+=c).on("end",()=>{
      try {
        let v=JSON.parse(d);
        for (const k of process.argv[1].split(".")) v = v?.[/^\d+$/.test(k) ? Number(k) : k];
        console.log(v === undefined || v === null ? "" : v);
      } catch { console.log(""); }
    });' "$1"
}

[ -x "$ROOT/bin/medcare" ] || { echo "✗ 未找到 bin/medcare，请先 make build" >&2; exit 1; }

echo "→ 启动实例（端口 $PORT）"
"$ROOT/bin/medcare" -data-dir "$TMP" -web-dir "$ROOT/web/dist" -port "$PORT" >"$TMP/log" 2>&1 &
PID=$!

for _ in $(seq 1 60); do
  curl -fsS "http://127.0.0.1:$PORT/api/health" >/dev/null 2>&1 && break
  kill -0 "$PID" 2>/dev/null || { echo "✗ 进程退出" >&2; cat "$TMP/log" >&2; exit 1; }
  sleep 0.25
done

PASS=$(node -e '
  const s=require("fs").readFileSync(process.argv[1],"utf8");
  const m=s.match(/密\s*码：\s*([A-Za-z0-9]+)/);
  console.log(m?m[1]:"");' "$TMP/log")
[ -n "$PASS" ] || { echo "✗ 未取到初始密码" >&2; cat "$TMP/log" >&2; exit 1; }

B="http://127.0.0.1:$PORT"
C="$TMP/cookies"

echo "→ 登录"
curl -fsS -c "$C" -X POST "$B/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"admin\",\"password\":\"$PASS\"}" >/dev/null

echo "→ 建药品（每包装 24 粒）"
MED=$(curl -fsS -b "$C" -X POST "$B/api/medicines" -H 'Content-Type: application/json' \
  -d '{"name":"验收用二甲双胍","unit":"片","per_pack_qty":24}' | jqget id)
[ -n "$MED" ] || { echo "✗ 建药品失败" >&2; exit 1; }
echo "  medicine_id=$MED"

echo "→ 入库 2 盒（2 × 24 = 48 粒）"
STOCK=$(curl -fsS -b "$C" -X POST "$B/api/medicines/$MED/stock-in" -H 'Content-Type: application/json' \
  -d '{"packs":2,"batch_no":"ACC-1"}' | jqget stock_quantity)
[ "$STOCK" = "48" ] || { echo "✗ 入库后库存=$STOCK, 期望 48" >&2; exit 1; }
echo "  库存 = $STOCK"

echo "→ 建计划（每天 09:00，每次 1 片）"
PLAN=$(curl -fsS -b "$C" -X POST "$B/api/plans" -H 'Content-Type: application/json' \
  -d "{\"medicine_id\":$MED,\"dose_amount\":1,\"dose_unit\":\"片\",\"frequency_type\":\"daily\",\"times\":[\"09:00\"]}" | jqget id)
[ -n "$PLAN" ] || { echo "✗ 建计划失败" >&2; exit 1; }

echo "→ 未来 7 天预览"
PV=$(curl -fsS -b "$C" "$B/api/plans/$PLAN/preview?days=7" | jqget count)
[ "$PV" = "7" ] || { echo "✗ 预览条数=$PV, 期望 7" >&2; exit 1; }
echo "  预览 = $PV 次"

echo "→ 读取今日待办（懒生成）"
EV=$(curl -fsS -b "$C" "$B/api/events" | jqget items.0.id)
[ -n "$EV" ] || { echo "✗ 未生成待办事件" >&2; exit 1; }
echo "  event_id=$EV"

echo "→ 今日看板（聚合）"
TOTAL=$(curl -fsS -b "$C" "$B/api/dashboard" | jqget counts.total)
[ "$TOTAL" = "1" ] || { echo "✗ 看板总数=$TOTAL, 期望 1" >&2; exit 1; }
echo "  看板条目 = $TOTAL"

echo "→ 打卡（扣 1 片）"
curl -fsS -b "$C" -X POST "$B/api/events/$EV/complete" >/dev/null
S1=$(curl -fsS -b "$C" "$B/api/medicines/$MED" | jqget medicine.stock_quantity)
[ "$S1" = "47" ] || { echo "✗ 打卡后库存=$S1, 期望 47" >&2; exit 1; }
echo "  库存 = $S1"

echo "→ 撤销打卡（回滚 1 片）"
curl -fsS -b "$C" -X POST "$B/api/events/$EV/undo" >/dev/null
S2=$(curl -fsS -b "$C" "$B/api/medicines/$MED" | jqget medicine.stock_quantity)
[ "$S2" = "48" ] || { echo "✗ 撤销后库存=$S2, 期望 48" >&2; exit 1; }
echo "  库存 = $S2"

echo "→ 通知渠道（站内兜底）"
CH=$(curl -fsS -b "$C" "$B/api/channels" | jqget items.0.id)
[ -n "$CH" ] || { echo "✗ 没有站内渠道" >&2; exit 1; }
curl -fsS -b "$C" -X POST "$B/api/channels/$CH/test" >/dev/null
UNREAD=$(curl -fsS -b "$C" "$B/api/inbox/unread-count" | jqget unread)
[ "$UNREAD" -ge 1 ] || { echo "✗ 测试消息未进入收件箱" >&2; exit 1; }
echo "  收件箱未读 = $UNREAD"

echo "→ 统计口径"
TOTAL=$(curl -fsS -b "$C" "$B/api/stats/overview" | jqget total)
[ "$TOTAL" = "1" ] || { echo "✗ 统计 total=$TOTAL, 期望 1" >&2; exit 1; }
echo "  今日事件总数 = $TOTAL"

echo "→ 操作日志"
LOGS=$(curl -fsS -b "$C" "$B/api/logs" | jqget total)
[ "$LOGS" -ge 2 ] || { echo "✗ 日志条数=$LOGS, 期望 >= 2" >&2; exit 1; }
echo "  日志条数 = $LOGS"

echo "→ 备份快照"
BK=$(curl -fsS -b "$C" -X POST "$B/api/backups" | jqget name)
[ -n "$BK" ] || { echo "✗ 创建备份失败" >&2; exit 1; }
echo "  备份 = $BK"

echo "✓ 验收通过：48 → 47 → 48，通知/统计/日志/备份均可用"
