<template>
  <div class="page">
    <header class="head">
      <div>
        <h1>通知渠道</h1>
        <p class="sub">站内消息是兜底通道，不会漏</p>
      </div>
      <AppButton icon="plus" variant="primary" size="sm" @click="openCreate">添加</AppButton>
    </header>

    <p v-if="loading" class="empty">加载中…</p>

    <div v-else class="list">
      <div v-for="c in items" :key="c.id" class="row">
        <div class="main">
          <div class="name-line">
            <span class="name">{{ c.name }}</span>
            <span class="tag">{{ typeLabel(c.type) }}</span>
            <span v-if="c.builtin" class="tag tag--soft">内置</span>
            <span v-if="!c.enabled" class="tag tag--off">已停用</span>
          </div>
          <div class="meta">
            <span v-if="c.type !== 'inapp' && !c.has_config" class="warn">配置缺失</span>
          </div>
        </div>
        <div class="ops">
          <button type="button" :disabled="testing === c.id" @click="test(c)">
            {{ testing === c.id ? '发送中…' : '测试' }}
          </button>
          <button v-if="!c.builtin" type="button" @click="openEdit(c)">编辑</button>
          <button v-if="!c.builtin" type="button" class="danger" @click="remove(c)">删除</button>
        </div>
      </div>
    </div>

    <AppModal v-model="formOpen" :title="editing ? '编辑渠道' : '添加渠道'" wide>
      <AppSelect v-model="form.type" label="类型" :options="types" :disabled="!!editing" />
      <AppInput v-model="form.name" label="名称" placeholder="例如：我的邮箱" />

      <template v-if="form.type === 'smtp'">
        <div class="grid2">
          <AppInput v-model="form.host" label="SMTP 服务器" placeholder="smtp.example.com" />
          <AppInput v-model="form.port" label="端口" type="number" inputmode="numeric" hint="587 或 465" />
        </div>
        <div class="grid2">
          <AppInput v-model="form.username" label="用户名" placeholder="选填" />
          <AppInput v-model="form.password" label="密码 / 授权码" type="password" />
        </div>
        <div class="grid2">
          <AppInput v-model="form.from" label="发件人" placeholder="选填" />
          <AppInput v-model="form.to" label="收件人" required placeholder="me@example.com" />
        </div>
        <label class="switch">
          <span>使用 465 直连 TLS</span>
          <input v-model="form.use_tls" type="checkbox" />
        </label>
      </template>

      <template v-if="form.type === 'dingtalk' || form.type === 'feishu'">
        <AppInput v-model="form.webhook" label="Webhook 地址" required placeholder="https://..." />
        <AppInput v-model="form.secret" label="加签密钥" placeholder="选填" />
        <AppInput v-model="form.keyword" label="自定义关键词" placeholder="选填，消息会自动带上" />
      </template>

      <template v-if="form.type === 'sms'">
        <AppSelect v-model="form.sms_provider" label="短信服务商" :options="smsProviders" />
        <AppInput v-model="form.sms_phone" label="接收号码" required placeholder="13800138000，多个用逗号分隔" />
        <AppInput
          v-model="form.sms_access_key"
          :label="form.sms_provider === 'tencent' ? 'SecretId' : 'AccessKey ID'"
          required
        />
        <AppInput
          v-model="form.sms_secret_key"
          :label="form.sms_provider === 'tencent' ? 'SecretKey' : 'AccessKey Secret'"
          type="password"
          required
        />
        <AppInput v-model="form.sms_sign_name" label="短信签名" required placeholder="例如：用药管理" />
        <AppInput
          v-model="form.sms_template"
          :label="form.sms_provider === 'tencent' ? '模板 ID' : '模板 Code'"
          required
          placeholder="阿里云 SMS_123456 / 腾讯云 123456"
        />
        <template v-if="form.sms_provider === 'tencent'">
          <AppInput v-model="form.sms_app_id" label="SdkAppId" required placeholder="1400000000" />
          <AppInput v-model="form.sms_region" label="地域" placeholder="ap-guangzhou" />
        </template>
        <p class="hint">
          短信模板需先在运营商后台审核通过。模板正文请使用两个变量
          <code>{{ '${title}' }}</code> 与 <code>{{ '${body}' }}</code>，分别对应提醒标题与内容。
        </p>
      </template>

      <template v-if="form.type === 'serverchan'">
        <AppInput
          v-model="form.send_key"
          label="SendKey"
          required
          placeholder="SCT123456T..."
          hint="在 sct.ftqq.com 登录后获取"
        />
        <p class="hint">
          Server 酱免费版约每分钟 1 条，短时间多条提醒可能被限流；把用药时间错开会更稳。
        </p>
      </template>

      <template v-if="form.type === 'webhook'">
        <AppInput v-model="form.webhook" label="Webhook 地址" required placeholder="https://..." />
      </template>

      <label class="switch">
        <span>启用该渠道</span>
        <input v-model="form.enabled" type="checkbox" />
      </label>

      <p v-if="editing" class="hint">出于安全考虑，配置不会回显；保存时需重新填写。</p>
      <p v-if="error" class="err">{{ error }}</p>

      <template #footer>
        <AppButton variant="ghost" @click="formOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="saving" @click="save">保存</AppButton>
      </template>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import AppButton from '../components/AppButton.vue'
import AppInput from '../components/AppInput.vue'
import AppModal from '../components/AppModal.vue'
import AppSelect from '../components/AppSelect.vue'
import { channelApi } from '../api/medcare'
import type { Channel } from '../api/types'
import { ui } from '../stores/ui'

const items = ref<Channel[]>([])
const loading = ref(false)
const formOpen = ref(false)
const saving = ref(false)
const testing = ref<number | null>(null)
const error = ref('')
const editing = ref<Channel | null>(null)

const types = [
  { value: 'smtp', label: '邮件（SMTP）' },
  { value: 'dingtalk', label: '钉钉机器人' },
  { value: 'feishu', label: '飞书机器人' },
  { value: 'webhook', label: '通用 Webhook' },
  { value: 'sms', label: '短信' },
  { value: 'serverchan', label: 'Server 酱' },
]

const smsProviders = [
  { value: 'aliyun', label: '阿里云' },
  { value: 'tencent', label: '腾讯云' },
]

const form = reactive({
  type: 'webhook',
  name: '',
  enabled: true,
  host: '',
  port: 587 as number | string,
  username: '',
  password: '',
  from: '',
  to: '',
  use_tls: false,
  webhook: '',
  secret: '',
  keyword: '',
  // 短信
  sms_provider: 'aliyun',
  sms_access_key: '',
  sms_secret_key: '',
  sms_sign_name: '',
  sms_template: '',
  sms_phone: '',
  sms_region: 'ap-guangzhou',
  sms_app_id: '',
  // Server 酱
  send_key: '',
})

function typeLabel(t: string) {
  if (t === 'inapp') return '站内消息'
  return types.find((x) => x.value === t)?.label ?? t
}

function num(v: number | string) {
  return typeof v === 'number' ? v : Number(v) || 0
}

async function load() {
  loading.value = true
  try {
    const res = await channelApi.list()
    items.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
}

function reset() {
  Object.assign(form, {
    type: 'webhook',
    name: '',
    enabled: true,
    host: '',
    port: 587,
    username: '',
    password: '',
    from: '',
    to: '',
    use_tls: false,
    webhook: '',
    secret: '',
    keyword: '',
  })
}

function openCreate() {
  editing.value = null
  reset()
  error.value = ''
  formOpen.value = true
}

function openEdit(c: Channel) {
  editing.value = c
  reset()
  form.type = c.type
  form.name = c.name
  form.enabled = c.enabled
  error.value = ''
  formOpen.value = true
}

function buildConfig() {
  switch (form.type) {
    case 'smtp':
      return {
        host: form.host.trim(),
        port: num(form.port),
        username: form.username.trim(),
        password: form.password,
        from: form.from.trim(),
        to: form.to.trim(),
        use_tls: form.use_tls,
      }
    case 'dingtalk':
    case 'feishu':
      return {
        webhook: form.webhook.trim(),
        secret: form.secret.trim(),
        keyword: form.keyword.trim(),
      }
    case 'sms':
      return {
        sms_provider: form.sms_provider,
        sms_access_key: form.sms_access_key.trim(),
        sms_secret_key: form.sms_secret_key.trim(),
        sms_sign_name: form.sms_sign_name.trim(),
        sms_template: form.sms_template.trim(),
        sms_phone: form.sms_phone.trim(),
        sms_region: form.sms_region.trim(),
        sms_app_id: form.sms_app_id.trim(),
      }
    case 'serverchan':
      return { send_key: form.send_key.trim() }
    default:
      return { webhook: form.webhook.trim() }
  }
}

async function save() {
  error.value = ''
  saving.value = true
  try {
    const payload = {
      type: form.type,
      name: form.name.trim() || typeLabel(form.type),
      enabled: form.enabled,
      config: buildConfig(),
    }
    if (editing.value) {
      await channelApi.update(editing.value.id, payload)
      ui.toast('已保存', 'ok')
    } else {
      await channelApi.create(payload)
      ui.toast('渠道已添加，建议先点「测试」', 'ok')
    }
    formOpen.value = false
    await load()
  } catch (e) {
    error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

async function test(c: Channel) {
  testing.value = c.id
  try {
    const res = await channelApi.test(c.id)
    ui.toast(res.message || '测试消息已发送', 'ok')
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '测试失败', 'error')
  } finally {
    testing.value = null
  }
}

async function remove(c: Channel) {
  try {
    await channelApi.remove(c.id)
    ui.toast('已删除', 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '删除失败', 'error')
  }
}

onMounted(load)
</script>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
}
h1 {
  margin: 0 0 4px;
  font-size: 20px;
  font-weight: 700;
}
.sub {
  margin: 0;
  color: var(--muted);
  font-size: 13px;
}
.list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 13px 14px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
}
.main {
  flex: 1;
  min-width: 0;
}
.name-line {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
.name {
  font-size: 15px;
  font-weight: 600;
}
.tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface-2);
  font-size: 11px;
  font-weight: 600;
  color: var(--muted);
}
.tag--soft {
  background: var(--primary-soft);
  color: var(--primary);
}
.tag--off {
  background: color-mix(in srgb, var(--danger) 12%, transparent);
  color: var(--danger);
}
.meta {
  margin-top: 4px;
  font-size: 12px;
}
.warn {
  color: var(--warn);
}
.ops {
  display: flex;
  gap: 6px;
  flex: 0 0 auto;
}
.ops button {
  min-height: 32px;
  padding: 0 10px;
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--muted);
  font-size: 12px;
  font-weight: 600;
}
.ops button.danger {
  color: var(--danger);
}
.ops button:disabled {
  opacity: 0.5;
}
.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.switch {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: var(--tap);
  padding: 0 14px;
  margin-bottom: 14px;
  border-radius: var(--radius);
  background: var(--surface-2);
  font-size: 14px;
}
.switch input {
  width: 20px;
  height: 20px;
  accent-color: var(--primary);
}
.hint {
  margin: 0 0 8px;
  font-size: 12px;
  color: var(--muted);
}
.err {
  margin: 0 0 8px;
  color: var(--danger);
  font-size: 13px;
}
.empty {
  margin: 40px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}
</style>
