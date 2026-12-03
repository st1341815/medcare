const BASE = 'http://127.0.0.1:8899'
const COOKIE = process.argv[2]
const H = { 'Content-Type': 'application/json', Cookie: COOKIE }
let pass = 0, fail = 0
const failures = []

async function api(path, method = 'GET', body) {
  const res = await fetch(BASE + path, { method, headers: H, body: body ? JSON.stringify(body) : undefined })
  const text = await res.text()
  let json = null
  try { json = text ? JSON.parse(text) : null } catch { /* 非 JSON */ }
  return { status: res.status, json, text }
}
function check(name, ok, detail = '') {
  if (ok) { pass++; console.log('  ✓', name) }
  else { fail++; failures.push(name + (detail ? ' — ' + detail : '')); console.log('  ✗', name, detail) }
}

console.log('【1】药品 CRUD')
const created = await api('/api/medicines', 'POST', {
  name: '压测临时药品', spec: '10mg×10片', form: '片剂', route: '口服',
  category: '测试', unit: '片', per_pack_qty: 10, low_stock_threshold: 5,
})
check('创建药品', created.status === 201 && created.json?.id > 0, 'status=' + created.status)
const mid = created.json.id
const got = await api(`/api/medicines/${mid}`)
check('读取详情', got.json?.medicine?.name === '压测临时药品')
const updated = await api(`/api/medicines/${mid}`, 'PUT', {
  name: '压测临时药品-改', spec: '20mg×10片', form: '片剂', route: '口服',
  category: '测试', unit: '片', per_pack_qty: 10, low_stock_threshold: 5,
})
check('更新药品', updated.status === 200 && updated.json?.name === '压测临时药品-改')

console.log('【2】库存操作')
const si = await api(`/api/medicines/${mid}/stock-in`, 'POST', {
  quantity: 20, batch_no: 'TEST-B1', expiry_date: '2027-12-31', supplier: '测试供应商',
})
check('入库 20', si.json?.stock_quantity === 20, '实际=' + si.json?.stock_quantity)
const so = await api(`/api/medicines/${mid}/stock-out`, 'POST', { quantity: 5, reason: '测试出库' })
check('出库 5 → 15', so.json?.stock_quantity === 15, '实际=' + so.json?.stock_quantity)
const so2 = await api(`/api/medicines/${mid}/stock-out`, 'POST', { quantity: 999 })
check('超量出库被拒', so2.status >= 400, 'status=' + so2.status)
const adj = await api(`/api/medicines/${mid}/adjust`, 'POST', { quantity: 18, reason: '盘点调整' })
check('调整至目标值 18', adj.json?.stock_quantity === 18, '实际=' + adj.json?.stock_quantity)

const batches = await api(`/api/medicines/${mid}/batches`)
const bid = batches.json?.items?.[0]?.id
const be = await api(`/api/medicines/${mid}/batches/${bid}`, 'PUT', {
  batch_no: 'TEST-B1-改', expiry_date: '2028-06-30', supplier: '新供应商', quantity: 16,
})
// adjust 会额外创建一个「调整批次」，所以主批次从 15 改到 16 后
// 总库存 = 16 + 3 = 19，而不是 16
check('编辑批次后总库存同步更新', be.json?.stock_quantity === 19, '实际=' + be.json?.stock_quantity)

const movs = await api(`/api/medicines/${mid}/movements`)
const mvCount = movs.json?.total ?? 0
check('流水条数 ≥4', mvCount >= 4, '实际=' + mvCount)
const mvId = movs.json?.items?.[0]?.id
const md = await api(`/api/medicines/${mid}/movements/${mvId}`, 'DELETE')
check('删除一条流水', md.json?.ok === true)
const afterDel = await api(`/api/medicines/${mid}/movements`)
check('流水减少 1 条', (afterDel.json?.total ?? 0) === mvCount - 1)

const delB = await api(`/api/medicines/${mid}/batches/${bid}`, 'DELETE')
check('删除批次（无引用）', delB.status === 200)

console.log('【3】归档 / 恢复')
const ar = await api(`/api/medicines/${mid}`, 'DELETE')
check('归档', ar.json?.archived === true)
const listArchived = await api('/api/medicines?include_archived=1')
check('归档后仍可见（include_archived）', listArchived.json.items.some(x => x.id === mid))
const rs = await api(`/api/medicines/${mid}/restore`, 'POST')
check('恢复', rs.json?.archived === false)

console.log('【4】处方生命周期')
const p1 = await api('/api/prescriptions', 'POST', {
  title: '压测处方', hospital: '测试医院', doctor: '测试医生', diagnosis: '测试诊断',
  start_date: new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Shanghai' }),
  end_date: new Date(Date.now() + 6 * 86400000).toLocaleDateString('sv-SE', { timeZone: 'Asia/Shanghai' }),
  items: [
    { medicine_id: mid, dose_amount: 1, dose_unit: '片', frequency_type: 'daily', times: ['08:00', '20:00'] },
  ],
})
check('开处方', p1.status === 201, 'status=' + p1.status)
check('生成待办 >0', (p1.json?.created_events ?? 0) > 0, '实际=' + p1.json?.created_events)
const pid = p1.json?.prescription?.id
const v1 = await api(`/api/prescriptions/${pid}/void`, 'POST')
check('作废处方', v1.json?.prescription?.status === 'voided')
check('作废结束计划', (v1.json?.ended_plans ?? 0) >= 1)
const v2 = await api(`/api/prescriptions/${pid}/void`, 'POST')
check('重复作废被拒', v2.status >= 400, 'status=' + v2.status)
const pEmpty = await api('/api/prescriptions', 'POST', { title: '空处方', items: [] })
check('空处方被拒', pEmpty.status >= 400)
const pBad = await api('/api/prescriptions', 'POST', {
  title: '日期错乱', start_date: '2026-12-10', end_date: '2026-12-01',
  items: [{ medicine_id: mid, dose_amount: 1, times: ['09:00'] }],
})
check('结束早于开始被拒', pBad.status >= 400)

console.log('【5】数据一致性')
const all = await api('/api/medicines?include_archived=1')
let mismatch = 0
for (const m of all.json.items.slice(0, 20)) {
  const d = await api(`/api/medicines/${m.id}`)
  const bs = d.json?.batches || []
  const sum = bs.reduce((s, b) => s + b.quantity_remaining, 0)
  if (Math.abs(sum - m.stock_quantity) > 0.001) {
    mismatch++
    console.log(`    ⚠ ${m.name}: 库存 ${m.stock_quantity} ≠ 批次合计 ${sum}`)
  }
}
check('库存与批次合计一致（抽查 20 个）', mismatch === 0, `不一致 ${mismatch} 个`)

const events = await api('/api/events')
check('今日待办可读', Array.isArray(events.json?.items))

console.log('【6】备份 / OCR / 系统')
const bk = await api('/api/backups', 'POST', {})
check('创建备份', bk.status === 201 || bk.status === 200, 'status=' + bk.status)
const bkl = await api('/api/backups')
check('备份列表', (bkl.json?.items?.length ?? 0) >= 1, '实际=' + bkl.json?.items?.length)
const s3cfg = await api('/api/backups/s3/config')
check('S3 配置可读', s3cfg.json?.bucket === 'medcare-backup')
const s3test = await api('/api/backups/s3/test', 'POST')
check('未配置 S3 时给出明确错误', s3test.status === 502 && s3test.json?.error?.message?.includes('Endpoint'), 'status=' + s3test.status)
const sched = await api('/api/backups/schedule')
// 该用例会改动配置，重复跑时读到的可能已是上次保存的值，所以只校验格式
check('定时配置可读且时间格式合法', /^\d{2}:\d{2}$/.test(sched.json?.time ?? ''), '实际=' + sched.json?.time)
const badSched = await api('/api/backups/schedule', 'PUT', { enabled: true, time: '25:99', keep: 7 })
check('非法时间被拒', badSched.status >= 400)
const goodSched = await api('/api/backups/schedule', 'PUT', { enabled: true, time: '04:30', keep: 5 })
check('保存定时配置', goodSched.json?.config?.time === '04:30')
const ocr = await api('/api/medicines/ocr', 'POST')
check('OCR 无文件时报错', ocr.status === 400)
const reset = await api('/api/system/reset', 'POST', { confirm: '随便' })
check('重置确认文字错误被拒', reset.status === 400)

console.log(`\n结果：通过 ${pass}，失败 ${fail}`)
if (failures.length) { console.log('失败项：'); failures.forEach(f => console.log('  -', f)) }
