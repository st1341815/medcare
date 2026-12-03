<template>
  <div class="page">
    <header class="head">
      <div>
        <h1>用药计划</h1>
        <p class="sub">{{ plans.length }} 条进行中</p>
      </div>
      <AppButton icon="plus" variant="primary" size="sm" @click="goNew">新建</AppButton>
    </header>

    <p v-if="loading" class="empty">加载中…</p>
    <p v-else-if="plans.length === 0" class="empty">还没有计划，点「新建」排一条</p>

    <div v-else class="list">
      <button v-for="p in plans" :key="p.id" type="button" class="row" @click="goEdit(p.id)">
        <div class="main">
          <div class="name-line">
            <span class="name">{{ p.title || medicineName(p.medicine_id) }}</span>
            <span class="tag" :class="`tag--${p.status}`">{{ statusLabel(p.status) }}</span>
          </div>
          <div class="freq">
            {{ freqLabel(p) }}
            <span v-if="p.times.length">· {{ p.times.join('、') }}</span>
            <span v-else-if="p.frequency_type === 'interval_hours'">
              · 每 {{ p.interval_hours }} 小时
            </span>
          </div>
          <div class="meta">
            <span>{{ fmtQty(p.dose_amount) }}{{ p.dose_unit || '' }} / 次</span>
            <span v-if="p.end_date">至 {{ p.end_date }}</span>
            <span v-if="!p.notifications_enabled" class="muted">已关提醒</span>
          </div>
        </div>
        <AppIcon name="more" :size="16" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppIcon from '../components/AppIcon.vue'
import { medicineApi, planApi } from '../api/medcare'
import type { Medicine, Plan } from '../api/types'
import { ui } from '../stores/ui'

const router = useRouter()
const plans = ref<Plan[]>([])
const meds = ref<Medicine[]>([])
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    const [p, m] = await Promise.all([planApi.list(), medicineApi.list()])
    plans.value = p.items
    meds.value = m.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
}

function medicineName(id: number) {
  return meds.value.find((m) => m.id === id)?.name ?? '药品已删除'
}

function statusLabel(s: string) {
  const map: Record<string, string> = {
    active: '进行中',
    paused: '已暂停',
    ended: '已结束',
    completed: '已完成',
    archived: '已归档',
  }
  return map[s] ?? s
}

function freqLabel(p: Plan) {
  switch (p.frequency_type) {
    case 'daily':
      return '每天'
    case 'every_n_days':
      return `每 ${p.interval_days} 天`
    case 'weekly':
      return `每周${p.weekdays.map((w) => '一二三四五六日'[w - 1]).join('、')}`
    case 'interval_hours':
      return `每 ${p.interval_hours} 小时`
    case 'custom_dates':
      return '自定义日期'
    default:
      return p.frequency_type
  }
}

function fmtQty(v: number) {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, '')
}

function goNew() {
  router.push({ name: 'plan-new' })
}

function goEdit(id: number) {
  router.push({ name: 'plan-edit', params: { id } })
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
.empty {
  margin: 40px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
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
  width: 100%;
  padding: 13px 14px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
  text-align: left;
  color: var(--muted);
}
.main {
  flex: 1;
  min-width: 0;
}
.name-line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.name {
  font-size: 15px;
  font-weight: 600;
  color: var(--text);
}
.tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface-2);
  font-size: 11px;
  font-weight: 600;
}
.tag--active {
  background: color-mix(in srgb, var(--ok) 14%, transparent);
  color: var(--ok);
}
.tag--paused {
  background: color-mix(in srgb, var(--warn) 16%, transparent);
  color: var(--warn);
}
.freq {
  margin-top: 4px;
  font-size: 13px;
  color: var(--text);
}
.meta {
  display: flex;
  gap: 10px;
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted);
}
.muted {
  opacity: 0.7;
}
</style>
