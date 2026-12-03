// 用 GitHub Data API 推送：直连 github.com 的 git 传输被反复重置，
// 但 api.github.com 可用。逐个创建 blob → 组装 tree → 建 commit → 更新 ref。
import { execSync } from 'node:child_process'
import { readFileSync } from 'node:fs'

const OWNER = 'st1341815'
const REPO = 'medcare'
const TOKEN = process.env.GH_TOKEN
const API = 'https://api.github.com'

if (!TOKEN) {
  console.error('缺少 GH_TOKEN')
  process.exit(1)
}

async function gh(path, method = 'GET', body) {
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

// 空仓库不接受 blob API（409），先用 Contents API 放一个文件把分支建出来
let baseCommit = null
try {
  const existing = await gh(`/repos/${OWNER}/${REPO}/git/ref/heads/main`)
  baseCommit = existing.object.sha
  console.log('仓库已有 main，基于其提交增量更新')
} catch {
  const init = await gh(`/repos/${OWNER}/${REPO}/contents/.gitkeep`, 'PUT', {
    message: 'chore: 初始化仓库',
    content: Buffer.from('').toString('base64'),
  })
  baseCommit = init.commit.sha
  console.log('✓ 已初始化 main 分支')
}

// 列出要上传的文件（git 已按 .gitignore 过滤）
const files = execSync('git ls-files', { encoding: 'utf8' })
  .split('\n')
  .filter(Boolean)

console.log(`准备上传 ${files.length} 个文件`)

// 并发 6 个创建 blob
const tree = []
let done = 0
const CONCURRENCY = 6
let cursor = 0

async function worker() {
  while (cursor < files.length) {
    const i = cursor++
    const path = files[i]
    const content = readFileSync(path).toString('base64')
    const blob = await gh(`/repos/${OWNER}/${REPO}/git/blobs`, 'POST', {
      content,
      encoding: 'base64',
    })
    tree.push({ path, mode: '100644', type: 'blob', sha: blob.sha })
    done++
    if (done % 25 === 0) console.log(`  已上传 ${done}/${files.length}`)
  }
}

await Promise.all(Array.from({ length: CONCURRENCY }, worker))
console.log(`✓ ${done} 个 blob 就绪`)

// 这里给的是完整快照，所以不需要 base_tree
const newTree = await gh(`/repos/${OWNER}/${REPO}/git/trees`, 'POST', { tree })
console.log('✓ tree:', newTree.sha.slice(0, 7))

const message = execSync('git log -1 --pretty=%B', { encoding: 'utf8' }).trim()
const commit = await gh(`/repos/${OWNER}/${REPO}/git/commits`, 'POST', {
  message,
  tree: newTree.sha,
  parents: baseCommit ? [baseCommit] : [],
  author: {
    name: 'uncle13',
    email: 'st1341815@users.noreply.github.com',
    date: new Date().toISOString(),
  },
})
console.log('✓ commit:', commit.sha.slice(0, 7))

try {
  await gh(`/repos/${OWNER}/${REPO}/git/refs`, 'POST', {
    ref: 'refs/heads/main',
    sha: commit.sha,
  })
  console.log('✓ 分支 main 已创建')
} catch (e) {
  await gh(`/repos/${OWNER}/${REPO}/git/refs/heads/main`, 'PATCH', {
    sha: commit.sha,
    force: true,
  })
  console.log('✓ 分支 main 已更新')
}

console.log(`\n完成：https://github.com/${OWNER}/${REPO}`)
