const BASE = 'http://127.0.0.1:8899'
const COOKIE = process.argv[2]
const H = { Cookie: COOKIE }

async function timeIt(path) {
  const t0 = performance.now()
  const res = await fetch(BASE + path, { headers: H })
  const body = await res.text()
  const ms = performance.now() - t0
  return { path, ms, status: res.status, size: body.length }
}

const endpoints = [
  ['GET', '/api/medicines', '药品列表（100 条）'],
  ['GET', '/api/medicines?low_stock=1', '低库存筛选'],
  ['GET', '/api/medicines?include_archived=1', '含归档筛选'],
  ['GET', '/api/plans', '计划列表'],
  ['GET', '/api/prescriptions', '处方列表（50 张）'],
  ['GET', '/api/prescriptions?status=active', '处方-进行中'],
  ['GET', '/api/events', '今日待办'],
  ['GET', '/api/stats/overview?days=30', '统计概览 30 天'],
  ['GET', '/api/stats/trend?days=30', '趋势 30 天'],
  ['GET', '/api/stats/trend?days=90', '趋势 90 天'],
  ['GET', '/api/stats/breakdown?days=30', '分布 30 天'],
  ['GET', '/api/stats/stock', '库存统计'],
  ['GET', '/api/calendar', '日历（365 天）'],
  ['GET', '/api/inbox', '消息列表'],
  ['GET', '/api/logs?limit=50', '操作日志'],
]

console.log('接口'.padEnd(34), '平均', '  最小 ', ' 最大 ', ' 大小')
console.log('-'.repeat(70))
const results = []
for (const [, path, label] of endpoints) {
  const runs = []
  let size = 0
  for (let i = 0; i < 3; i++) {
    const r = await timeIt(path)
    runs.push(r.ms)
    size = r.size
  }
  const avg = runs.reduce((a, b) => a + b, 0) / runs.length
  const min = Math.min(...runs)
  const max = Math.max(...runs)
  results.push({ path, label, avg, min, max, size })
  console.log(
    label.padEnd(30),
    String(Math.round(avg) + 'ms').padStart(6),
    String(Math.round(min) + 'ms').padStart(6),
    String(Math.round(max) + 'ms').padStart(6),
    String(Math.round(size / 1024) + 'KB').padStart(7),
  )
}
const total = results.reduce((s, r) => s + r.avg, 0)
console.log('-'.repeat(70))
console.log('合计平均耗时:', Math.round(total) + 'ms', '| 最慢:', results.sort((a, b) => b.avg - a.avg)[0].label)
