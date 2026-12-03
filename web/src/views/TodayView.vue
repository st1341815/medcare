<template>
  <div class="today">
    <header class="head">
      <div>
        <h1>{{ dateLabel }}</h1>
        <p class="sub">{{ summary }}</p>
      </div>
      <button class="refresh" type="button" :disabled="loading" aria-label="刷新" @click="load">
        <AppIcon name="refresh" :size="18" />
      </button>
    </header>

    <div class="progress">
      <div class="bar"><i :style="{ width: percent + '%' }" /></div>
      <span class="tabular">{{ counts.done }}/{{ counts.total }}</span>
    </div>

    <div v-if="counts.overdue > 0" class="alert">
      <AppIcon name="alert" :size="16" />
      <span>有 {{ counts.overdue }} 项已逾期，先处理它们</span>
    </div>

    <p v-if="loading && !data" class="empty">加载中…</p>
    <p v-else-if="!data || data.items.length === 0" class="empty">
      今天没有用药安排。去「计划」里建一条吧。
    </p>

    <section v-for="g in groups" :key="g.slot" class="group">
      <h2 class="group-title">{{ g.label }}</h2>
      <article
        v-for="it in g.items"
        :key="it.id"
        class="item"
        :class="{
          'item--overdue': it.overdue,
          'item--done': it.status === 'done',
          'item--skipped': it.status === 'skipped',
        }"
      >
        <div class="time tabular">{{ hhmm(it.scheduled_at) }}</div>

        <div class="info">
          <div class="name">
            {{ it.medicine_name }}
            <span class="dose">{{ fmtDose(it) }}</span>
          </div>
          <div class="meta">
            <span>库存 {{ fmtQty(it.stock_quantity) }}{{ it.medicine_unit }}</span>
            <span v-if="it.overdue" class="badge badge--danger">
              逾期 {{ it.overdue_minutes }} 分钟
            </span>
            <span v-else-if="it.was_missed" class="badge badge--warn">曾漏服</span>
            <span v-if="it.low_stock" class="badge badge--warn">库存偏低</span>
            <span v-if="it.status === 'skipped'" class="badge">已跳过</span>
          </div>
        </div>

        <div class="actions">
          <button
            v-if="it.status === 'pending' || it.status === 'missed'"
            class="check"
            type="button"
            aria-label="打卡完成"
            :disabled="busy === it.id"
            @click="complete(it)"
          >
            <AppIcon name="check" :size="20" />
          </button>
          <button
            v-else-if="it.status === 'done'"
            class="undo"
            type="button"
            aria-label="撤销"
            :disabled="busy === it.id"
            @click="undo(it)"
          >
            <AppIcon name="undo" :size="18" />
          </button>
          <button
            v-if="it.status !== 'skipped'"
            class="more"
            type="button"
            aria-label="更多操作"
            @click="openMenu(it)"
          >
            <AppIcon name="more" :size="18" />
          </button>
        </div>
      </article>
    </section>

    <AppModal v-model="menuOpen" :title="menuItem?.medicine_name ?? '操作'">
      <div class="menu">
        <button type="button" @click="snooze(15)">稍后 15 分钟</button>
        <button type="button" @click="snooze(30)">稍后 30 分钟</button>
        <button type="button" @click="snooze(60)">稍后 1 小时</button>
        <button v-if="menuItem?.status !== 'missed'" type="button" class="warn" @click="markMissed">
          标记为漏服
        </button>
        <button type="button" class="danger" @click="skip">跳过本次</button>
      </div>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import AppModal from '../components/AppModal.vue'
import { dashboardApi, eventApi } from '../api/medcare'
import type { Dashboard, DashboardItem } from '../api/types'
import { ui } from '../stores/ui'

const data = ref<Dashboard | null>(null)
const loading = ref(false)
const busy = ref<number | null>(null)
const menuOpen = ref(false)
const menuItem = ref<DashboardItem | null>(null)

const groups = computed(() => data.value?.groups ?? [])
const counts = computed(
  () => data.value?.counts ?? { total: 0, done: 0, missed: 0, pending: 0, skipped: 0, overdue: 0 },
)
const percent = computed(() =>
  counts.value.total > 0 ? Math.round((counts.value.done / counts.value.total) * 100) : 0,
)

const dateLabel = computed(() =>
  new Date().toLocaleDateString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    month: 'long',
    day: 'numeric',
    weekday: 'long',
  }),
)

const summary = computed(() => {
  const c = counts.value
  if (c.total === 0) return '今天没有安排'
  const parts = [`共 ${c.total} 次`, `已完成 ${c.done}`]
  if (c.missed > 0) parts.push(`漏服 ${c.missed}`)
  if (c.pending > 0) parts.push(`待办 ${c.pending}`)
  return parts.join(' · ')
})

/** 后端存 UTC，展示固定北京时间（不跟随设备时区）。 */
function hhmm(iso: string) {
  if (!iso) return '--:--'
  return new Date(iso).toLocaleTimeString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

function fmtQty(v: number) {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, '')
}

function fmtDose(it: DashboardItem) {
  const unit = it.actual_unit || it.medicine_unit
  return `${fmtQty(it.dose_amount)}${unit}`
}

async function load() {
  loading.value = true
  try {
    data.value = await dashboardApi.get()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
}

async function complete(it: DashboardItem) {
  busy.value = it.id
  try {
    const res = await eventApi.complete(it.id, {
      version: it.version,
      deduct_stock: true,
    })
    ui.toast(res.changed ? '已打卡' : '这条已经完成过了', res.changed ? 'ok' : 'info')
    await load()
  } catch (e) {
    const msg = e instanceof Error ? e.message : '打卡失败'
    ui.toast(msg, 'error')
  } finally {
    busy.value = null
  }
}

async function undo(it: DashboardItem) {
  busy.value = it.id
  try {
    await eventApi.undo(it.id)
    ui.toast('已撤销，库存已回滚', 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '撤销失败', 'error')
  } finally {
    busy.value = null
  }
}

function openMenu(it: DashboardItem) {
  menuItem.value = it
  menuOpen.value = true
}

async function snooze(minutes: number) {
  if (!menuItem.value) return
  try {
    await eventApi.snooze(menuItem.value.id, minutes)
    menuOpen.value = false
    ui.toast(`已稍后 ${minutes} 分钟`, 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '操作失败', 'error')
  }
}

async function markMissed() {
  if (!menuItem.value) return
  try {
    await eventApi.miss(menuItem.value.id)
    menuOpen.value = false
    ui.toast('已标记为漏服', 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '操作失败', 'error')
  }
}

async function skip() {
  if (!menuItem.value) return
  try {
    await eventApi.skip(menuItem.value.id, '手动跳过')
    menuOpen.value = false
    ui.toast('已跳过本次', 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '操作失败', 'error')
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
.refresh {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  color: var(--muted);
  background: var(--surface);
  border: 1px solid var(--border);
}
.refresh:disabled {
  opacity: 0.5;
}

.progress {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}
.bar {
  flex: 1;
  height: 8px;
  border-radius: 999px;
  background: var(--surface-2);
  overflow: hidden;
}
.bar i {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--primary);
  transition: width 0.35s ease;
}
.progress span {
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
}

.alert {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  margin-bottom: 14px;
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--danger) 10%, var(--surface));
  color: var(--danger);
  font-size: 13px;
  font-weight: 600;
}

.empty {
  margin: 32px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}

.group {
  margin-bottom: 18px;
}
.group-title {
  margin: 0 0 8px;
  font-size: 13px;
  font-weight: 700;
  color: var(--muted);
  letter-spacing: 0.04em;
}

.item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  margin-bottom: 8px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
  transition: opacity 0.2s ease, border-color 0.2s ease;
}
.item--overdue {
  border-color: color-mix(in srgb, var(--danger) 45%, var(--border));
  box-shadow: inset 3px 0 0 var(--danger);
}
.item--done {
  opacity: 0.62;
}
.item--done .name {
  text-decoration: line-through;
  text-decoration-color: var(--muted);
}
.item--skipped {
  opacity: 0.45;
}

.time {
  flex: 0 0 auto;
  width: 44px;
  font-size: 13px;
  font-weight: 700;
  color: var(--muted);
}
.info {
  flex: 1;
  min-width: 0;
}
.name {
  font-size: 15px;
  font-weight: 600;
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}
.dose {
  font-size: 13px;
  font-weight: 500;
  color: var(--muted);
}
.meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted);
}
.badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface-2);
  font-size: 11px;
  font-weight: 600;
}
.badge--danger {
  background: color-mix(in srgb, var(--danger) 14%, transparent);
  color: var(--danger);
}
.badge--warn {
  background: color-mix(in srgb, var(--warn) 16%, transparent);
  color: var(--warn);
}

.actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
.check,
.undo,
.more {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  transition: background 0.15s ease, transform 0.08s ease;
}
.check {
  background: var(--primary-soft);
  color: var(--primary);
}
.check:active {
  transform: scale(0.92);
}
.undo {
  background: var(--surface-2);
  color: var(--muted);
}
.more {
  background: transparent;
  color: var(--muted);
}
.more:hover {
  background: var(--surface-2);
}

.menu {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.menu button {
  min-height: var(--tap);
  padding: 0 14px;
  border-radius: var(--radius);
  text-align: left;
  font-size: 15px;
  font-weight: 500;
  background: var(--surface-2);
}
.menu button.warn {
  color: var(--warn);
}
.menu button.danger {
  color: var(--danger);
}
</style>
