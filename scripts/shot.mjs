// 用 CDP 给页面截图：node scripts/shot.mjs <url> <out.png> [cookieName=value] [width] [height]
//
// 为什么不直接 chromium --screenshot：需要先注入会话 cookie，
// 命令行模式没法带上登录态，只能截到登录页。
import { spawn } from 'node:child_process'
import fs from 'node:fs/promises'

const [url, out = '/tmp/shot.png', cookieArg = '', wArg = '390', hArg = '844', clickSel = ''] = process.argv.slice(2)
if (!url) {
  console.error('用法: node shot.mjs <url> <out.png> [name=value] [width] [height]')
  process.exit(1)
}
const width = Number(wArg)
const height = Number(hArg)
const port = 9222 + Math.floor(Math.random() * 500)

const chrome = spawn(
  'chromium',
  [
    '--headless=new',
    '--disable-gpu',
    '--no-sandbox',
    '--hide-scrollbars',
    '--force-device-scale-factor=1',
    `--remote-debugging-port=${port}`,
    `--window-size=${width},${height}`,
    'about:blank',
  ],
  { stdio: 'ignore' },
)

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function waitReady() {
  for (let i = 0; i < 150; i++) {
    try {
      const r = await fetch(`http://127.0.0.1:${port}/json/version`)
      if (r.ok) return await r.json()
    } catch {
      /* 还没起来 */
    }
    await sleep(100)
  }
  throw new Error('CDP 未就绪')
}

let ws
let seq = 0
const pending = new Map()

function send(method, params = {}, sessionId) {
  return new Promise((resolve, reject) => {
    const id = ++seq
    pending.set(id, { resolve, reject })
    ws.send(JSON.stringify({ id, method, params, sessionId }))
  })
}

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
      if (msg.error) reject(new Error(msg.error.message))
      else resolve(msg.result)
    }
  })

  const { targetId } = await send('Target.createTarget', { url: 'about:blank' })
  const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true })

  const s = sessionId
  await send('Page.enable', {}, s)
  await send('Network.enable', {}, s)
  await send('Emulation.setDeviceMetricsOverride', {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: width < 600,
  }, s)

  if (cookieArg) {
    const idx = cookieArg.indexOf('=')
    const name = cookieArg.slice(0, idx)
    const value = cookieArg.slice(idx + 1)
    const host = new URL(url).hostname
    await send('Network.setCookie', { name, value, domain: host, path: '/' }, s)
  }

  await send('Page.navigate', { url }, s)
  // 等网络静默：SPA 还要跑一轮 fetch 才渲染数据
  await sleep(2200)
  // 可选：先点一下某个元素（比如打开弹层），再截图
  if (clickSel) {
    await send('Runtime.evaluate', {
      expression: `document.querySelector(${JSON.stringify(clickSel)})?.click()`,
    }, s)
    await sleep(600)
  }

  const shot = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false }, s)
  await fs.writeFile(out, Buffer.from(shot.data, 'base64'))
  console.log(`✓ ${out}  ${width}x${height}`)

  // 顺便把渲染后的可见文本打出来，便于在无图形环境下核对内容
  const text = await send(
    'Runtime.evaluate',
    { expression: 'document.body.innerText', returnByValue: true },
    s,
  )
  const plain = (text.result?.value ?? '').replace(/\n{2,}/g, '\n').trim()
  if (plain) {
    console.log('--- 页面文本 ---')
    console.log(plain.slice(0, 900))
    console.log('---------------')
  }
} finally {
  try {
    ws?.close()
  } catch {
    /* ignore */
  }
  chrome.kill('SIGKILL')
}
