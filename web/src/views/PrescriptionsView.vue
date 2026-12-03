<template>
  <div class="page">
    <header class="head">
      <div>
        <h1>处方</h1>
        <p class="sub">按处方开药，处方里每种药会生成一条用药计划</p>
      </div>
      <AppButton icon="plus" variant="primary" size="sm" @click="goNew">开处方</AppButton>
    </header>

    <div class="chips">
      <button
        v-for="c in filters"
        :key="c.key"
        type="button"
        :class="{ active: filter === c.key }"
        @click="setFilter(c.key)"
      >
        {{ c.label }}
      </button>
    </div>

    <p v-if="loading" class="empty">加载中…</p>
    <p v-else-if="items.length === 0" class="empty">
      {{ filter === 'all' ? '还没有处方，点「开处方」开始' : '这个状态下没有处方' }}
    </p>

    <div v-else class="list">
      <article v-for="p in items" :key="p.id" class="card" :class="`card--${p.status}`">
        <div class="card-head">
          <div class="title-line">
            <span class="title">{{ p.title }}</span>
            <span class="tag" :class="`tag--${p.status}`">{{ statusText(p.status) }}</span>
          </div>
          <span class="date-range">
            {{ p.start_date }}<template v-if="p.end_date"> ~ {{ p.end_date }}</template>
            <template v-else>起</template>
          </span>
        </div>

        <div class="meta">
          <span v-if="p.hospital">{{ p.hospital }}</span>
          <span v-if="p.department">{{ p.department }}</span>
          <span v-if="p.doctor">{{ p.doctor }} 医生</span>
          <span v-if="p.diagnosis" class="diag">诊断：{{ p.diagnosis }}</span>
        </div>

        <ul class="items">
          <li v-for="it in p.items" :key="it.id">
            <span class="med">{{ it.medicine_name }}</span>
            <span class="dose">{{ fmtQty(it.dose_amount) }}{{ it.dose_unit }}</span>
            <span class="freq">{{ freqLabel(it) }}</span>
            <span v-if="it.times.length" class="times">{{ it.times.join('、') }}</span>
          </li>
        </ul>

        <div v-if="p.note" class="note">{{ p.note }}</div>

        <div class="ops">
          <span v-if="p.status === 'voided' && p.voided_at" class="voided-at">
            作废于 {{ shortTime(p.voided_at) }}
          </span>
          <span v-else-if="p.status === 'expired'" class="voided-at">疗程已结束</span>
          <AppButton
            v-if="p.status === 'active'"
            size="sm"
            variant="ghost"
            @click="askVoid(p)"
          >
            作废
          </AppButton>
        </div>
      </article>
    </div>

    <AppModal v-model="confirmOpen" title="作废处方">
      <p class="confirm-text">
        作废后处方「{{ pending?.title }}」不再运行：关联的用药计划会结束，今天及以后的待办会被清空。
        <br /><br />
        历史记录保留，但 <strong>不能恢复，也不能再编辑</strong>。确定作废吗？
      </p>
      <template #footer>
        <AppButton variant="ghost" @click="confirmOpen = false">取消</AppButton>
        <AppButton variant="danger" :loading="voiding" @click="doVoid">确认作废</AppButton>
      </template>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppModal from '../components/AppModal.vue'
import { prescriptionApi } from '../api/medcare'
import type { Prescription, PrescriptionItem } from '../api/types'
import { ui } from '../stores/ui'

const router = useRouter()
const items = ref<Prescription[]>([])
const loading = ref(false)
const filter = ref<'all' | 'active' | 'voided' | 'expired'>('active')

const confirmOpen = ref(false)
const pending = ref<Prescription | null>(null)
const voiding = ref(false)

const filters = [
  { key: 'active' as const, label: '进行中' },
  { key: 'voided' as const, label: '已作废' },
  { key: 'expired' as const, label: '已结束' },
  { key: 'all' as const, label: '全部' },
]

function statusText(s: string) {
  return s === 'active' ? '进行中' : s === 'voided' ? '已作废' : s === 'expired' ? '疗程结束' : s
}

function fmtQty(v: number) {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, '')
}

function freqLabel(it: PrescriptionItem) {
  switch (it.frequency_type) {
    case 'daily':
      return '每天'
    case 'every_n_days':
      return `每 ${it.interval_days} 天`
    case 'weekly':
      return `每周${it.weekdays.map((w) => '一二三四五六日'[w - 1]).join('、')}`
    case 'interval_hours':
      return `每 ${it.interval_hours} 小时`
    default:
      return it.frequency_type
  }
}

function shortTime(iso: string) {
  if (!iso) return ''
  return new Date(iso).toLocaleString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

async function load() {
  loading.value = true
  try {
    const res = await prescriptionApi.list(filter.value === 'all' ? undefined : filter.value)
    items.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
}

function setFilter(k: 'all' | 'active' | 'voided' | 'expired') {
  filter.value = k
  load()
}

function goNew() {
  router.push({ name: 'prescription-new' })
}

function askVoid(p: Prescription) {
  pending.value = p
  confirmOpen.value = true
}

async function doVoid() {
  if (!pending.value) return
  voiding.value = true
  try {
    const res = await prescriptionApi.void(pending.value.id)
    confirmOpen.value = false
    ui.toast(`已作废，结束 ${res.ended_plans} 条计划`, 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '作废失败', 'error')
  } finally {
    voiding.value = false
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
  margin-bottom: 14px;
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
.chips {
  display: flex;
  gap: 8px;
  margin-bottom: 14px;
  overflow-x: auto;
}
.chips button {
  min-height: 34px;
  padding: 0 14px;
  border-radius: 999px;
  background: var(--surface);
  border: 1px solid var(--border);
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
}
.chips button.active {
  background: var(--primary-soft);
  border-color: transparent;
  color: var(--primary);
}
.list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.card {
  padding: 14px;
  border-radius: var(--radius-lg);
  background: var(--surface);
  border: 1px solid var(--border);
}
.card--voided,
.card--expired {
  opacity: 0.7;
}
.card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}
.title-line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}
.title {
  font-size: 15px;
  font-weight: 700;
}
.tag {
  padding: 1px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: var(--surface-2);
  color: var(--muted);
}
.tag--active {
  background: color-mix(in srgb, var(--ok) 14%, transparent);
  color: var(--ok);
}
.tag--voided {
  background: color-mix(in srgb, var(--danger) 12%, transparent);
  color: var(--danger);
}
.tag--expired {
  background: var(--surface-2);
  color: var(--muted);
}
.date-range {
  flex: 0 0 auto;
  font-size: 12px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 6px;
  font-size: 12px;
  color: var(--muted);
}
.diag {
  color: var(--text);
  opacity: 0.8;
}
.items {
  margin: 10px 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.items li {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 10px;
  border-radius: 8px;
  background: var(--surface-2);
  font-size: 13px;
}
.med {
  font-weight: 600;
}
.dose {
  color: var(--muted);
}
.freq {
  color: var(--muted);
  font-size: 12px;
}
.times {
  font-size: 12px;
  color: var(--primary);
  font-variant-numeric: tabular-nums;
}
.note {
  margin-top: 8px;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.6;
}
.ops {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--border);
}
.voided-at {
  font-size: 11px;
  color: var(--muted);
}
.empty {
  margin: 40px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}
.confirm-text {
  margin: 0;
  font-size: 14px;
  line-height: 1.75;
}
</style>
