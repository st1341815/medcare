// 用 CDP 在页面里执行一段 JS 并打印结果：node scripts/eval.mjs <url> <expr> [cookie] [w] [h]
import { spawn } from 'node:child_process'

const [url, expr, cookieArg = '', wArg = '1280', hArg = '900'] = process.argv.slice(2)
if (!url || !expr) {
  console.error('用法: node eval.mjs <url> <expr> [cookie] [width] [height]')
  process.exit(1)
}
const width = Number(wArg)
const height = Number(hArg)
const port = 9800 + Math.floor(Math.random() * 400)
const chrome = spawn(
  'chromium',
  ['--headless=new', '--disable-gpu', '--no-sandbox', `--remote-debugging-port=${port}`,
   `--window-size=${width},${height}`, 'about:blank'],
  { stdio: 'ignore' },
)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function waitReady() {
  for (let i = 0; i < 150; i++) {
    try {
      const r = await fetch(`http://127.0.0.1:${port}/json/version`)
      if (r.ok) return await r.json()
    } catch { /* 等 */ }
    await sleep(100)
  }
  throw new Error('CDP 未就绪')
}

let ws
let seq = 0
const pending = new Map()
const send = (method, params = {}, sessionId) =>
  new Promise((resolve, reject) => {
    const id = ++seq
    pending.set(id, { resolve, reject })
    ws.send(JSON.stringify({ id, method, params, sessionId }))
  })

try {
  const ver = await waitReady()
  ws = new WebSocket(ver.webSocketDebuggerUrl)
  await new Promise((res, rej) => {
    ws.addEventListener('open', res, { once: true })
    ws.addEventListener('error', rej, { once: true })
  })
  ws.addEventListener('message', (ev) => {
    const msg = JSON.parse(ev.data)
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id)
      pending.delete(msg.id)
      msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result)
    }
  })
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' })
  const { sessionId: s } = await send('Target.attachToTarget', { targetId, flatten: true })
  await send('Page.enable', {}, s)
  await send('Network.enable', {}, s)
  if (cookieArg) {
    const idx = cookieArg.indexOf('=')
    const host = new URL(url).hostname
    await send('Network.setCookie', {
      name: cookieArg.slice(0, idx),
      value: cookieArg.slice(idx + 1),
      domain: host,
      path: '/',
    }, s)
  }
  await send('Page.navigate', { url }, s)
  await sleep(2200)
  const res = await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true }, s)
  console.log(JSON.stringify(res.result?.value ?? res.result?.description ?? null, null, 2))
} finally {
  try { ws?.close() } catch { /* ignore */ }
  chrome.kill('SIGKILL')
}
