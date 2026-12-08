<template>
  <div class="page">
    <h1>设置</h1>

    <!-- 账号 -->
    <AppCard title="账号">
      <div class="line">
        <span class="k">用户名</span>
        <span class="v">{{ auth.username }}</span>
      </div>
      <div class="actions">
        <template v-if="!auth.fnos">
          <AppButton size="sm" variant="ghost" @click="pwdOpen = true">修改密码</AppButton>
          <AppButton size="sm" variant="ghost" @click="logout">退出登录</AppButton>
        </template>
        <p v-else class="hint" style="margin: 0">
          身份由飞牛账号管理，无需单独登录；退出请使用飞牛右上角的账号菜单。
        </p>
      </div>
    </AppCard>

    <!-- 用药记录 -->
    <AppCard title="用药记录">
      <template #action>
        <button
          type="button"
          class="toggle"
          :class="{ on: prefs.backfill_enabled }"
          :aria-pressed="prefs.backfill_enabled"
          :disabled="prefsSaving"
          aria-label="允许补录历史漏记"
          @click="toggleBackfill"
        >
          <span class="knob" />
        </button>
      </template>
      <p class="hint" style="margin-top: 0">
        开启后，「今天」页可以切换到最近 30 天的任意日期，并显示「待补录 · 最近 7 天」区块，
        用来补记当时确实吃过、只是忘了点打卡的用药。
      </p>
      <p class="hint">
        默认关闭，防止误点：补录会真实扣库存，漏服后补记计入完成率但不计入按时率。
        补完可以再关掉。
      </p>
      <p v-if="prefsMsg" class="hint" :class="prefsError ? 'bad' : 'good'">{{ prefsMsg }}</p>
    </AppCard>

    <!-- App 接入 -->
    <AppCard title="App 接入">
      <template #action>
        <AppButton size="sm" variant="soft" :loading="appKeyCreating" @click="createAppKey">
          生成密钥
        </AppButton>
      </template>
      <p class="hint" style="margin-top: 0">
        安卓客户端「用药打卡」用这里的密钥登录。密钥加密保存在本机，随时可以点「查看」再复制。
      </p>
      <p v-if="appKeys.length === 0" class="hint">还没有生成过密钥</p>

      <div v-for="k in appKeys" :key="k.id" class="appkey">
        <div class="appkey-head">
          <span class="appkey-name">{{ k.name }}</span>
          <code class="appkey-prefix">{{ k.prefix }}…</code>
        </div>

        <dl class="appkey-facts">
          <div>
            <dt>客户端</dt>
            <dd>{{ k.last_client || uaModel(k.last_ua) || '未接入' }}</dd>
          </div>
          <div>
            <dt>IP</dt>
            <dd class="mono">{{ k.last_ip || '—' }}</dd>
          </div>
          <div>
            <dt>接入</dt>
            <dd>{{ k.access_count }} 次</dd>
          </div>
          <div>
            <dt>最近</dt>
            <dd>{{ k.last_used_at ? shortTime(k.last_used_at) : '从未使用' }}</dd>
          </div>
        </dl>

        <div class="appkey-ops">
          <button type="button" :disabled="!k.has_plain" @click="revealKey(k)">
            {{ k.has_plain ? '查看' : '不可查看' }}
          </button>
          <button type="button" @click="startRename(k)">改名</button>
          <button type="button" class="danger" @click="revokeAppKey(k)">撤销</button>
        </div>
      </div>
    </AppCard>

    <!-- 外观 -->
    <AppCard title="外观">
      <div class="line">
        <span class="k">主题</span>
        <div class="seg">
          <button
            v-for="t in themes"
            :key="t.value"
            type="button"
            :class="{ active: ui.theme === t.value }"
            @click="ui.setTheme(t.value)"
          >
            {{ t.label }}
          </button>
        </div>
      </div>
      <div class="line">
        <span class="k">配色</span>
        <div class="palettes">
          <button
            v-for="p in palettes"
            :key="p.key"
            type="button"
            class="swatch"
            :class="{ active: ui.palette === p.key }"
            :title="p.label"
            @click="ui.setPalette(p.key)"
          >
            <span class="dot" :style="{ background: p.color }" />
            <span class="swatch-label">{{ p.label }}</span>
          </button>
        </div>
      </div>
    </AppCard>

    <!-- 地点 -->
    <AppCard title="地点">
      <LocationManager />
    </AppCard>

    <!-- 备份 -->
    <AppCard title="备份">
      <template #action>
        <AppButton size="sm" variant="soft" :loading="creating" @click="createBackup">
          立即备份
        </AppButton>
      </template>
      <p v-if="backups.length === 0" class="hint">还没有备份</p>
      <div v-for="b in backups" :key="b.name" class="backup">
        <div class="backup-main">
          <span class="backup-name">{{ b.name }}</span>
          <span class="backup-meta">{{ humanSize(b.size) }} · {{ shortTime(b.created_at) }}</span>
        </div>
        <div class="backup-ops">
          <button type="button" @click="downloadBackup(b.name)">下载</button>
          <button type="button" class="danger" @click="askRestore(b.name)">恢复</button>
        </div>
      </div>
      <p class="hint">
        恢复会用备份覆盖当前数据库，操作前建议先「立即备份」一份当前的。
      </p>
    </AppCard>

    <!-- 对象存储 -->
    <AppCard title="对象存储">
      <template #action>
        <button
          type="button"
          class="toggle"
          :class="{ on: s3.enabled }"
          :aria-pressed="s3.enabled"
          aria-label="启用对象存储备份"
          @click="toggleS3"
        >
          <span class="knob" />
        </button>
      </template>

      <p class="hint" style="margin-top: 0">
        把备份同步到 S3 兼容存储（oneoss / MinIO / AWS S3 等）。填完先点「测试连接」。
      </p>

      <AppInput v-model="s3.endpoint" label="Endpoint" placeholder="http://127.0.0.1:9100" />
      <div class="grid2">
        <AppInput v-model="s3.bucket" label="Bucket" placeholder="medcare-backup" />
        <AppInput v-model="s3.prefix" label="路径前缀" placeholder="medcare/" />
      </div>
      <div class="grid2">
        <AppInput v-model="s3.access_key" label="Access Key" />
        <AppInput
          v-model="s3.secret_key"
          label="Secret Key"
          type="password"
          :placeholder="s3.has_secret ? '已设置，留空表示不修改' : '首次需填写'"
        />
      </div>

      <div class="row-ops">
        <AppButton size="sm" variant="soft" :loading="s3Testing" @click="testS3">测试连接</AppButton>
        <AppButton size="sm" :loading="s3Saving" @click="saveS3">保存配置</AppButton>
        <AppButton size="sm" variant="ghost" :loading="remoteLoading" @click="loadRemote">
          刷新远端
        </AppButton>
      </div>

      <p v-if="s3Msg" class="hint" :class="s3Error ? 'bad' : 'good'">{{ s3Msg }}</p>

      <div v-if="remote.length > 0" class="remote-list">
        <div v-for="r in remote" :key="r.key" class="backup">
          <div class="backup-main">
            <span class="backup-name">{{ r.name }}</span>
            <span class="backup-meta">{{ humanSize(r.size) }} · {{ shortTime(r.last_modified) }}</span>
          </div>
          <div class="backup-ops">
            <button type="button" class="danger" @click="askRestoreRemote(r)">恢复</button>
          </div>
        </div>
      </div>
      <p v-else-if="!remoteLoading && s3.enabled" class="hint">远端还没有备份。</p>
    </AppCard>

    <!-- 定时备份 -->
    <AppCard title="定时备份">
      <template #action>
        <button
          type="button"
          class="toggle"
          :class="{ on: sched.enabled }"
          :aria-pressed="sched.enabled"
          aria-label="启用定时备份"
          @click="toggleSched"
        >
          <span class="knob" />
        </button>
      </template>

      <div class="grid2">
        <AppInput v-model="sched.time" label="每天几点" placeholder="03:00" hint="24 小时制 HH:MM" />
        <AppInput
          v-model="sched.keep"
          label="本地保留份数"
          type="number"
          inputmode="numeric"
          hint="超出后自动清理最旧的"
        />
      </div>
      <p class="hint">
        到点自动做一次本地备份{{ s3.enabled ? '，并上传到对象存储' : '' }}。
        <span v-if="sched.last_run">上次执行：{{ sched.last_run }}</span>
      </p>
      <div class="row-ops">
        <AppButton size="sm" :loading="schedSaving" @click="saveSched">保存</AppButton>
        <AppButton size="sm" variant="soft" :loading="runningNow" @click="runBackupNow">
          立即跑一次
        </AppButton>
      </div>
      <p v-if="schedMsg" class="hint good">{{ schedMsg }}</p>
    </AppCard>

    <!-- 操作日志 -->
    <!-- 关于 -->
    <AppCard title="关于">
      <div class="line">
        <span class="k">版本</span>
        <span class="v tabular">v{{ appVersion || '—' }}</span>
      </div>
      <div class="line">
        <span class="k">开发者</span>
        <span class="v">uncle13</span>
      </div>
      <p class="hint">
        单人自托管用药管理。数据保存在本机 SQLite，不外传；不提供诊断或用药建议，请遵医嘱。
      </p>
    </AppCard>

    <!-- 危险操作：系统重置 -->
    <AppCard title="重置">
      <p class="hint" style="margin-top: 0">
        清空全部用药数据（药品、库存、计划、处方、记录、地点、通知渠道、消息与操作日志），
        回到刚安装的状态。<strong>账号、系统配置与备份文件会保留。</strong>
      </p>
      <AppButton size="sm" variant="danger" @click="openReset">重置所有数据</AppButton>
    </AppCard>

    <!-- 重置确认 -->
    <AppModal v-model="resetOpen" title="重置所有数据">
      <p class="warn-text">
        将删除<strong>全部用药数据</strong>，无法撤销。账号、系统配置与备份文件会保留。
      </p>
      <p class="warn-text" style="margin-top: 12px">
        请手动输入 <code>{{ RESET_TEXT }}</code> 以确认：
      </p>
      <div style="margin-top: 8px">
        <AppInput v-model="resetConfirm" placeholder="重置全部数据" />
      </div>
      <p v-if="resetError" class="err">{{ resetError }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="resetOpen = false">取消</AppButton>
        <AppButton
          variant="danger"
          :loading="resetting"
          :disabled="resetConfirm.trim() !== RESET_TEXT"
          @click="doReset"
        >
          确认重置
        </AppButton>
      </template>
    </AppModal>

    <!-- 从对象存储恢复确认 -->
    <AppModal v-model="remoteRestoreOpen" title="从对象存储恢复">
      <p class="warn-text">
        会用远端备份「{{ pendingRemote?.name }}」覆盖当前数据库，<strong>无法撤销</strong>。
        建议先「立即备份」一份当前的。
      </p>
      <template #footer>
        <AppButton variant="ghost" @click="remoteRestoreOpen = false">取消</AppButton>
        <AppButton variant="danger" :loading="restoringRemote" @click="doRestoreRemote">
          确认恢复
        </AppButton>
      </template>
    </AppModal>

    <!-- 改密码 -->
    <!-- 查看已有密钥 -->
    <AppModal v-model="viewKeyOpen" title="查看密钥">
      <p class="hint" style="margin-top: 0">这把密钥可以随时再查看，请勿外发。</p>
      <code class="keybox">{{ viewKeyValue }}</code>
      <template #footer>
        <AppButton variant="ghost" @click="viewKeyOpen = false">关闭</AppButton>
        <AppButton variant="primary" @click="copyViewKey">复制</AppButton>
      </template>
    </AppModal>

    <!-- 给客户端改名 -->
    <AppModal v-model="renameOpen" title="给客户端改名">
      <p class="hint" style="margin-top: 0">改个名字方便区分设备，比如「爸爸的手机」。</p>
      <AppInput v-model="renameName" label="名称" placeholder="安卓客户端" />
      <template #footer>
        <AppButton variant="ghost" @click="renameOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="renameSaving" @click="doRename">保存</AppButton>
      </template>
    </AppModal>

    <!-- 新密钥展示 -->
    <AppModal v-model="newKeyOpen" title="密钥已生成">
      <p class="hint" style="margin-top: 0">复制到手机 App 即可；以后随时可以在列表里点「查看」再复制。</p>
      <code class="keybox">{{ newKeyValue }}</code>
      <template #footer>
        <AppButton variant="ghost" @click="newKeyOpen = false">关闭</AppButton>
        <AppButton variant="primary" @click="copyKey">复制</AppButton>
      </template>
    </AppModal>

    <AppModal v-model="pwdOpen" title="修改密码">      <AppInput v-model="pwd.old" label="原密码" type="password" />
      <AppInput v-model="pwd.next" label="新密码" type="password" hint="至少 6 位" />
      <AppInput v-model="pwd.confirm" label="确认新密码" type="password" />
      <p v-if="pwdError" class="err">{{ pwdError }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="pwdOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="pwdSaving" @click="changePassword">保存</AppButton>
      </template>
    </AppModal>

    <!-- 恢复确认 -->
    <AppModal v-model="restoreOpen" title="确认恢复">
      <p class="warn-text">
        将用 <strong>{{ restoreName }}</strong> 覆盖当前全部数据。
        恢复后需要重新登录，且无法撤销。
      </p>
      <template #footer>
        <AppButton variant="ghost" @click="restoreOpen = false">取消</AppButton>
        <AppButton variant="danger" :loading="restoring" @click="doRestore">确认恢复</AppButton>
      </template>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppCard from '../components/AppCard.vue'
import LocationManager from '../components/LocationManager.vue'
import AppInput from '../components/AppInput.vue'
import AppModal from '../components/AppModal.vue'
import { appKeyApi, authApi, backupApi, backupS3Api, prefsApi, systemApi } from '../api/medcare'
import type { BackupSchedule, RemoteBackup, S3Config } from '../api/medcare'
import { download } from '../api/request'
import type { AppKeyItem, BackupFile } from '../api/types'
import { auth } from '../stores/auth'
import { appVersion, loadVersion } from '../stores/version'
import { ui } from '../stores/ui'

const router = useRouter()


const themes = [
  { value: 'auto' as const, label: '跟随系统' },
  { value: 'light' as const, label: '亮色' },
  { value: 'dark' as const, label: '暗色' },
]

const palettes = [
  { key: 'warm', label: '温润药本', color: '#8c6a4f' },
  { key: 'cool', label: '清风医疗', color: '#2f6fa8' },
  { key: 'night', label: '深夜护航', color: '#4c4f9c' },
  { key: 'coral', label: '柔光珊瑚', color: '#c25a48' },
  { key: 'mono', label: '素简黑白', color: '#222222' },
]

// 偏好开关：补录默认关闭，防止误操作改到已结算的历史记录
const prefs = reactive({ backfill_enabled: false })
const prefsSaving = ref(false)
const prefsMsg = ref('')
const prefsError = ref(false)

async function loadPrefs() {
  try {
    Object.assign(prefs, (await prefsApi.get()).prefs)
  } catch {
    // 读不到偏好不该让整页报错：保持默认（关闭）
  }
}

async function toggleBackfill() {
  const next = !prefs.backfill_enabled
  prefsSaving.value = true
  prefsMsg.value = ''
  try {
    const res = await prefsApi.save({ backfill_enabled: next })
    Object.assign(prefs, res.prefs)
    prefsMsg.value = next ? '已开启补录，「今天」页刷新后可用' : '已关闭补录'
    prefsError.value = false
  } catch (e) {
    prefsMsg.value = e instanceof Error ? e.message : '保存失败'
    prefsError.value = true
  } finally {
    prefsSaving.value = false
  }
}

// App 接入密钥
const appKeys = ref<AppKeyItem[]>([])
const appKeyCreating = ref(false)
const newKeyOpen = ref(false)
const newKeyValue = ref('')

async function loadAppKeys() {
  try {
    appKeys.value = (await appKeyApi.list()).items
  } catch {
    // 其它区块的失败不该拖垮整个设置页
  }
}

async function createAppKey() {
  appKeyCreating.value = true
  try {
    const r = await appKeyApi.create('安卓客户端')
    newKeyValue.value = r.key
    newKeyOpen.value = true
    await loadAppKeys()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '生成失败', 'error')
  } finally {
    appKeyCreating.value = false
  }
}

async function revokeAppKey(k: AppKeyItem) {
  if (!window.confirm(`撤销「${k.name}」的密钥？撤销后该设备立即失效。`)) return
  try {
    await appKeyApi.revoke(k.id)
    ui.toast('已撤销', 'ok')
    await loadAppKeys()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '撤销失败', 'error')
  }
}

async function copyKey() {
  try {
    await navigator.clipboard.writeText(newKeyValue.value)
    ui.toast('已复制', 'ok')
  } catch {
    ui.toast('复制失败，请长按手动选择', 'error')
  }
}

// 查看已有密钥
const viewKeyOpen = ref(false)
const viewKeyValue = ref('')

async function revealKey(k: AppKeyItem) {
  try {
    const r = await appKeyApi.reveal(k.id)
    viewKeyValue.value = r.key
    viewKeyOpen.value = true
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '查看失败', 'error')
  }
}

async function copyViewKey() {
  try {
    await navigator.clipboard.writeText(viewKeyValue.value)
    ui.toast('已复制', 'ok')
  } catch {
    ui.toast('复制失败，请长按手动选择', 'error')
  }
}

// 给客户端改名
const renameOpen = ref(false)
const renameSaving = ref(false)
const renameId = ref(0)
const renameName = ref('')

function startRename(k: AppKeyItem) {
  renameId.value = k.id
  renameName.value = k.name
  renameOpen.value = true
}

async function doRename() {
  const name = renameName.value.trim()
  if (!name) {
    ui.toast('名称不能为空', 'error')
    return
  }
  renameSaving.value = true
  try {
    await appKeyApi.rename(renameId.value, name)
    ui.toast('已改名', 'ok')
    renameOpen.value = false
    await loadAppKeys()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '改名失败', 'error')
  } finally {
    renameSaving.value = false
  }
}

/** 从 User-Agent 里抠出机型，App 没自报设备名时兜底显示 */
function uaModel(ua: string) {
  if (!ua) return ''
  const m = ua.match(/Android [^;]+;\s*([^;)]+?)\s*(?:Build\/|\))/)
  if (m) return m[1].trim()
  if (/iPhone/.test(ua)) return 'iPhone'
  return ua.slice(0, 32)
}

// 改密码
const pwdOpen = ref(false)
const pwdSaving = ref(false)
const pwdError = ref('')
const pwd = reactive({ old: '', next: '', confirm: '' })

// 备份
const backups = ref<BackupFile[]>([])
const creating = ref(false)
const restoreOpen = ref(false)
const restoring = ref(false)
const restoreName = ref('')

// 对象存储备份
const s3 = reactive<S3Config>({
  enabled: false,
  endpoint: '',
  bucket: 'medcare-backup',
  prefix: 'medcare/',
  region: 'us-east-1',
  access_key: '',
  secret_key: '',
  path_style: true,
  has_secret: false,
})
const s3Testing = ref(false)
const s3Saving = ref(false)
const s3Msg = ref('')
const s3Error = ref(false)
const remote = ref<RemoteBackup[]>([])
const remoteLoading = ref(false)

// 从对象存储恢复
const remoteRestoreOpen = ref(false)
const pendingRemote = ref<RemoteBackup | null>(null)
const restoringRemote = ref(false)

// 定时备份
const sched = reactive<BackupSchedule>({
  enabled: false,
  time: '03:00',
  keep: 7,
  last_run: '',
  upload_s3: false,
})
const schedSaving = ref(false)
const schedMsg = ref('')
const runningNow = ref(false)

// 系统重置
const RESET_TEXT = '重置全部数据'
const resetOpen = ref(false)
const resetConfirm = ref('')
const resetting = ref(false)
const resetError = ref('')

// 日志


function humanSize(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

function shortTime(iso: string) {
  return new Date(iso).toLocaleString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

async function changePassword() {
  pwdError.value = ''
  if (pwd.next.length < 6) {
    pwdError.value = '新密码至少 6 位'
    return
  }
  if (pwd.next !== pwd.confirm) {
    pwdError.value = '两次输入的新密码不一致'
    return
  }
  pwdSaving.value = true
  try {
    await authApi.changePassword(pwd.old, pwd.next)
    pwdOpen.value = false
    pwd.old = ''
    pwd.next = ''
    pwd.confirm = ''
    ui.toast('密码已修改', 'ok')
  } catch (e) {
    pwdError.value = e instanceof Error ? e.message : '修改失败'
  } finally {
    pwdSaving.value = false
  }
}

async function loadBackups() {
  try {
    const res = await backupApi.list()
    backups.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载备份失败', 'error')
  }
}

async function createBackup() {
  creating.value = true
  try {
    const f = await backupApi.create()
    ui.toast(`已备份 ${f.name}`, 'ok')
    await loadBackups()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '备份失败', 'error')
  } finally {
    creating.value = false
  }
}

function downloadBackup(name: string) {
  download(`/api/backups/${encodeURIComponent(name)}`)
}

function askRestore(name: string) {
  restoreName.value = name
  restoreOpen.value = true
}

async function doRestore() {
  restoring.value = true
  try {
    await backupApi.restore(restoreName.value)
    restoreOpen.value = false
    ui.toast('恢复完成，请重新登录', 'ok')
    auth.username = ''
    setTimeout(() => router.replace({ name: 'login' }), 600)
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '恢复失败', 'error')
  } finally {
    restoring.value = false
  }
}


async function loadS3() {
  try {
    const cfg = await backupS3Api.getConfig()
    Object.assign(s3, cfg)
    if (cfg.enabled) await loadRemote()
  } catch (e) {
    s3Msg.value = e instanceof Error ? e.message : '读取对象存储配置失败'
    s3Error.value = true
  }
}

function toggleS3() {
  s3.enabled = !s3.enabled
}

async function saveS3() {
  s3Saving.value = true
  s3Msg.value = ''
  s3Error.value = false
  try {
    const res = await backupS3Api.saveConfig({ ...s3 })
    Object.assign(s3, res.config)
    s3Msg.value = '配置已保存'
    ui.toast('对象存储配置已保存', 'ok')
  } catch (e) {
    s3Msg.value = e instanceof Error ? e.message : '保存失败'
    s3Error.value = true
  } finally {
    s3Saving.value = false
  }
}

async function testS3() {
  s3Testing.value = true
  s3Msg.value = ''
  s3Error.value = false
  try {
    // 先存再测：测试用的是库里的配置，不存的话改了也白测
    await backupS3Api.saveConfig({ ...s3 })
    const res = await backupS3Api.test()
    s3Msg.value = res.message
    s3.has_secret = true
    s3.secret_key = ''
  } catch (e) {
    s3Msg.value = e instanceof Error ? e.message : '连接失败'
    s3Error.value = true
  } finally {
    s3Testing.value = false
  }
}

async function loadRemote() {
  remoteLoading.value = true
  try {
    const res = await backupS3Api.listRemote()
    remote.value = res.items
  } catch (e) {
    s3Msg.value = e instanceof Error ? e.message : '读取远端备份失败'
    s3Error.value = true
  } finally {
    remoteLoading.value = false
  }
}

function askRestoreRemote(r: RemoteBackup) {
  pendingRemote.value = r
  remoteRestoreOpen.value = true
}

async function doRestoreRemote() {
  if (!pendingRemote.value) return
  restoringRemote.value = true
  try {
    const res = await backupS3Api.restoreFromS3(pendingRemote.value.key)
    remoteRestoreOpen.value = false
    ui.toast(res.message, 'ok')
    await loadBackups()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '恢复失败', 'error')
  } finally {
    restoringRemote.value = false
  }
}

async function loadSched() {
  try {
    Object.assign(sched, await backupS3Api.getSchedule())
  } catch {
    /* 读不到就用默认值 */
  }
}

function toggleSched() {
  sched.enabled = !sched.enabled
}

async function saveSched() {
  schedSaving.value = true
  schedMsg.value = ''
  try {
    const res = await backupS3Api.saveSchedule({ ...sched })
    Object.assign(sched, res.config)
    schedMsg.value = sched.enabled ? `已开启，每天 ${sched.time} 自动备份` : '已关闭定时备份'
    ui.toast('定时备份配置已保存', 'ok')
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '保存失败', 'error')
  } finally {
    schedSaving.value = false
  }
}

async function runBackupNow() {
  runningNow.value = true
  try {
    const res = await backupS3Api.runNow()
    schedMsg.value = `已生成 ${res.file.name}`
    ui.toast('备份完成', 'ok')
    await loadBackups()
    if (s3.enabled) await loadRemote()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '备份失败', 'error')
  } finally {
    runningNow.value = false
  }
}

function openReset() {
  resetConfirm.value = ''
  resetError.value = ''
  resetOpen.value = true
}

async function doReset() {
  resetError.value = ''
  if (resetConfirm.value.trim() !== RESET_TEXT) {
    resetError.value = `请输入「${RESET_TEXT}」`
    return
  }
  resetting.value = true
  try {
    const res = await systemApi.reset(resetConfirm.value.trim())
    resetOpen.value = false
    resetConfirm.value = ''
    ui.toast(`已重置，清空 ${res.total} 条数据`, 'ok')
    // 数据都清了，刷新一次让各页面回到空状态
    window.setTimeout(() => window.location.reload(), 800)
  } catch (e) {
    resetError.value = e instanceof Error ? e.message : '重置失败'
  } finally {
    resetting.value = false
  }
}

async function logout() {
  await auth.logout()
  router.replace({ name: 'login' })
}

onMounted(async () => {
  await Promise.all([loadBackups(), loadVersion(), loadS3(), loadSched(), loadAppKeys(), loadPrefs()])
})
</script>

<style scoped>
h1 {
  margin: 0 0 16px;
  font-size: 20px;
  font-weight: 700;
}
.page > :deep(.card) {
  margin-bottom: 12px;
}

.line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 0;
  flex-wrap: wrap;
}
.k {
  font-size: 13px;
  color: var(--muted);
  flex: 0 0 auto;
}
.v {
  font-size: 14px;
  font-weight: 600;
}
.actions {
  display: flex;
  gap: 8px;
  margin-top: 10px;
}

.seg {
  display: flex;
  gap: 3px;
  padding: 3px;
  border-radius: 999px;
  background: var(--surface-2);
}
.seg button {
  min-height: 30px;
  padding: 0 12px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  color: var(--muted);
}
.seg button.active {
  background: var(--surface);
  color: var(--text);
}

.palettes {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.swatch {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 32px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--surface);
  font-size: 12px;
  color: var(--muted);
}
.swatch.active {
  border-color: var(--primary);
  color: var(--text);
}
.swatch .dot {
  width: 12px;
  height: 12px;
  border-radius: 50%;
}

.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.row-ops {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin: 12px 0 6px;
}
.remote-list {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
/* 开关：40×22 的胶囊 + 弹性滑动的圆点 */
.toggle {
  position: relative;
  width: 40px;
  height: 22px;
  padding: 0;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--surface-2);
  transition: background 0.2s ease, border-color 0.2s ease;
}
.toggle.on {
  background: var(--primary);
  border-color: var(--primary);
}
.toggle .knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: #fff;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.2);
  transition: transform 0.22s cubic-bezier(0.34, 1.3, 0.5, 1);
}
.toggle.on .knob {
  transform: translateX(18px);
}
.hint.good {
  color: var(--ok);
}
.hint.bad {
  color: var(--danger);
}
.backup {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px solid var(--border);
}
.backup:last-of-type {
  border-bottom: none;
}
.backup-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.backup-name {
  font-size: 13px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.backup-meta {
  font-size: 11px;
  color: var(--muted);
}
.backup-ops {
  display: flex;
  gap: 6px;
}
.backup-ops button {
  min-height: 30px;
  padding: 0 10px;
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--muted);
  font-size: 12px;
  font-weight: 600;
}
.backup-ops button.danger {
  color: var(--danger);
}

.log {
  display: flex;
  align-items: baseline;
  gap: 8px;
  padding: 5px 0;
  font-size: 12px;
  border-bottom: 1px solid var(--border);
}
.log:last-child {
  border-bottom: none;
}
.log-action {
  flex: 0 0 auto;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface-2);
  font-weight: 600;
  color: var(--muted);
}
.log-detail {
  flex: 1;
  min-width: 0;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: ui-monospace, monospace;
  font-size: 11px;
}
.log-time {
  flex: 0 0 auto;
  color: var(--muted);
  font-size: 11px;
}

.hint {
  margin: 8px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
}
.err {
  margin: 0 0 8px;
  color: var(--danger);
  font-size: 13px;
}
.warn-text {
  margin: 0;
  font-size: 14px;
  line-height: 1.7;
}
.warn-text code {
  padding: 1px 6px;
  border-radius: 5px;
  background: var(--surface-2);
  font-weight: 700;
  color: var(--danger);
}

/* App 接入密钥 */
.appkey {
  padding: 10px 0;
  border-bottom: 1px solid var(--border);
}
.appkey:last-of-type {
  border-bottom: none;
}
.appkey-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}
.appkey-name {
  font-size: 13px;
  font-weight: 600;
}
.appkey-prefix {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  color: var(--muted);
}
.appkey-facts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(118px, 1fr));
  gap: 3px 14px;
  margin: 7px 0 9px;
}
.appkey-facts > div {
  display: flex;
  gap: 6px;
  min-width: 0;
}
.appkey-facts dt {
  font-size: 11px;
  color: var(--muted);
  flex: none;
}
.appkey-facts dd {
  font-size: 11px;
  margin: 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.appkey-facts .mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.appkey-ops {
  display: flex;
  gap: 14px;
}
.appkey-ops button {
  border: none;
  background: transparent;
  font-size: 12px;
  cursor: pointer;
  padding: 2px 0;
  color: var(--accent, #2f6fa8);
}
.appkey-ops button:disabled {
  color: var(--muted);
  cursor: not-allowed;
}
.appkey-ops button.danger {
  color: var(--danger);
}
.keybox {
  display: block;
  margin: 8px 0 4px;
  padding: 12px;
  border-radius: 8px;
  background: var(--surface-2);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 13px;
  line-height: 1.6;
  word-break: break-all;
  user-select: all;
}
</style>
