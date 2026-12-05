// 创建 GitHub Release 并上传安装包。
// 走 api.github.com 与 uploads.github.com（直连 github.com 的 git 传输不可用）。
import { readFileSync, statSync } from 'node:fs'
import { createReadStream } from 'node:fs'

const OWNER = 'st1341815'
const REPO = 'medcare'
const TAG = 'v1.0.6'
const TOKEN = process.env.GH_TOKEN
const API = 'https://api.github.com'

if (!TOKEN) {
  console.error('缺少 GH_TOKEN')
  process.exit(1)
}

const BODY = `安卓小组件改为自主调度刷新。

## 本次修复

- **小组件长时间不更新**：Android 的 \`updatePeriodMillis\` 只是「系统愿意唤醒的最小间隔」，在 Doze 与厂商后台限制下会被推迟到 2-3 小时。改为 \`AlarmManager.setAndAllowWhileIdle\` 自主调度：兜底 30 分钟，并在「下一条待打卡时间」前 1 分钟精准唤醒；新增「更新于 HH:mm」显示数据新鲜度；重启后自动恢复

## 历史修复

- **S3 写入失败**：minio-go 默认对 PutObject 使用 AWS 分块签名（\`STREAMING-AWS4-HMAC-SHA256-PAYLOAD\`），部分自建 S3 实现（如 oneoss）不支持，配置对象存储时测试报 \`Failed to read request body: chunk signature mismatch\`。改为普通 PUT + UNSIGNED-PAYLOAD，测试连接与备份上传两处都已修正

## 历史修复

- **关闭卡死**：优雅关闭整体限时 12 秒，超时强制退出。此前关闭流程会卡在 \`sql.DB.Close\` 等待后台连接归还，进程僵而不死、socket 却已被删除；飞牛应用中心看到 pid 还在就不重启，只报 \`not ready within 10s\`，界面上表现为「应用无法启动」
- **启动兜底**：启动脚本检测到「进程存活但 socket 缺失」时判定为僵死，自动清理并重启

## 完整功能

- **药品与库存**：批次管理、入库按盒换算、出库/调整/盘点、流水、效期与低库存告警、归档可恢复
- **处方与计划**：一张处方含多种药，保存即生成计划与待办；只有新增与作废；疗程到期自动收尾并推送；支持引用历史处方快速开方
- **今日看板**：时段分组、逾期置顶、打卡/撤销/稍后/跳过
- **统计**：完成率、按时率、连续天数、趋势与分布、365 天用药热力图
- **操作日志**：独立页面进主菜单，按类型/动作/时间筛选、关键词搜索、分页；内容中文化（实体与动作译成中文，回查药名/计划时间/剂量拼成摘要）；支持清空（需手打确认词）
- **安卓客户端**：原生 App（约 100KB，零第三方依赖）——今日打卡、撤销、补记、桌面小组件一点即打卡、7/14/30 天统计、深色模式
- **App 接入密钥**：设置页生成/查看/改名/撤销；记录客户端机型、IP、接入次数与首末时间；明文 AES-256-GCM 加密存储可随时再查看，校验只比对哈希
- **通知**：站内 / 邮件 / 钉钉 / 飞书 / Webhook / 短信（阿里云·腾讯云，自实现签名）/ Server 酱；合并投递、退避重试、过期提醒
- **拍照识别**：药品包装与处方笺，本地 rapidocr（引擎随包分发，装完即用）
- **备份**：本地快照、S3 兼容对象存储、每天定时备份与保留份数

## 安装

下载对应架构的 \`.fpk\`，在飞牛应用中心手动安装。

| 文件 | 架构 |
|---|---|
| \`medcare-lite_1.0.3_x86.fpk\` | Intel / AMD（x86_64） |

**数据位置**：\`/vol1/@appshare/medcare-lite/data/\` —— 卸载应用不会丢数据。

### 安卓客户端

下载 \`medcare-android-1.0.3.apk\` 直接安装（首次需允许「安装未知来源应用」）。

首次打开填写两项：服务端地址（如 \`https://你的域名:8443\`）、API Key。
API Key 在**应用 → 设置 → App 接入 → 生成密钥**里创建，之后可随时查看或撤销。

## 技术

Go 1.27 + SQLite（纯 Go，无 CGO）+ Vue 3.5。单二进制，交叉编译产出双架构。`

async function ghJSON(path, method, body) {
  const res = await fetch(API + path, {
    method,
    headers: {
      Authorization: `token ${TOKEN}`,
      Accept: 'application/vnd.github+json',
      'Content-Type': 'application/json',
      'User-Agent': 'medcare-release',
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  if (!res.ok) throw new Error(`${method} ${path} → ${res.status} ${text.slice(0, 300)}`)
  return text ? JSON.parse(text) : null
}

// 已有同名 release 就复用
let release
try {
  release = await ghJSON(`/repos/${OWNER}/${REPO}/releases/tags/${TAG}`)
  console.log('复用已有 Release:', release.id)
  // 说明文案可能已更新（比如补了 APK），复用时要同步过去
  release = await ghJSON(`/repos/${OWNER}/${REPO}/releases/${release.id}`, 'PATCH', {
    name: 'MedCare 1.0.6',
    body: BODY,
  })
} catch {
  release = await ghJSON(`/repos/${OWNER}/${REPO}/releases`, 'POST', {
    tag_name: TAG,
    name: 'MedCare 1.0.6',
    body: BODY,
    draft: false,
    prerelease: false,
  })
  console.log('✓ Release 已创建:', release.html_url)
}

// 上传资产（已存在则跳过）
const existing = new Set((release.assets || []).map((a) => a.name))

async function upload(file, name) {
  if (existing.has(name)) {
    console.log(`  跳过（已存在）: ${name}`)
    return
  }
  const size = statSync(file).size
  const stream = createReadStream(file)
  // 用 undici 的 duplex 支持流式上传，避免把 146MB 全读进内存
  const res = await fetch(
    `https://uploads.github.com/repos/${OWNER}/${REPO}/releases/${release.id}/assets?name=${encodeURIComponent(name)}`,
    {
      method: 'POST',
      headers: {
        Authorization: `token ${TOKEN}`,
        Accept: 'application/vnd.github+json',
        'Content-Type': 'application/octet-stream',
        'Content-Length': String(size),
        'User-Agent': 'medcare-release',
      },
      body: stream,
      duplex: 'half',
    },
  )
  const text = await res.text()
  if (!res.ok) throw new Error(`上传 ${name} 失败: ${res.status} ${text.slice(0, 300)}`)
  const j = JSON.parse(text)
  console.log(`  ✓ ${name} (${(size / 1048576).toFixed(0)}MB) 浏览器下载地址已就绪`)
  return j.browser_download_url
}

const files = [
  ['release/1.0.6/medcare-lite_1.0.6_x86.fpk', 'medcare-lite_1.0.6_x86.fpk'],
]

console.log('开始上传安装包…')
for (const [file, name] of files) {
  try {
    await upload(file, name)
  } catch (e) {
    console.error('  ✗', e.message)
  }
}

const final = await ghJSON(`/repos/${OWNER}/${REPO}/releases/tags/${TAG}`)
console.log('\nRelease:', final.html_url)
console.log('资产:')
for (const a of final.assets || []) {
  console.log(`  ${a.name}  ${(a.size / 1048576).toFixed(0)}MB  ${a.state}`)
}
