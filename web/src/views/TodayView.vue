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

    <!-- 日期切换：仅在设置里开启「允许补录」后出现，避免误操作改到已结算的日期 -->
    <div v-if="backfillOn" class="daynav">
      <button
        class="daynav__btn"
        type="button"
        aria-label="前一天"
        :disabled="day <= minDay"
        @click="shiftDay(-1)"
      >
        ‹
      </button>
      <label class="daynav__pick">
        <input
          type="date"
          :value="day"
          :min="minDay"
          :max="maxDay"
          aria-label="选择日期"
          @change="onPickDate"
        />
      </label>
      <button
        class="daynav__btn"
        type="button"
        aria-label="后一天"
        :disabled="day >= maxDay"
        @click="shiftDay(1)"
      >
        ›
      </button>
      <button v-if="!isToday" class="daynav__today" type="button" @click="goToday">
        回今天
      </button>
    </div>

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
            v-if="(it.status === 'pending' || it.status === 'missed') && (isToday || backfillOn)"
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

    <!-- 待补录：最近几天的漏记/未完成，一键补记（需在设置里开启） -->
    <section v-if="backfillOn && backlog.length" class="group backlog">
      <h2 class="group-title">待补录 · 最近 {{ BACKLOG_DAYS }} 天</h2>
      <article v-for="it in backlog" :key="'b' + it.id" class="item item--backlog">
        <div class="time tabular">{{ mmdd(it.local_date) }}</div>
        <div class="info">
          <div class="name">
            {{ it.medicine_name }}
            <span class="dose">{{ fmtDose(it) }}</span>
          </div>
          <div class="meta">
            <span>{{ hhmm(it.scheduled_at) }}</span>
            <span class="badge badge--warn">
              {{ it.status === 'missed' ? '漏服未补' : '已过点未记' }}
            </span>
          </div>
        </div>
        <div class="actions">
          <button
            class="check"
            type="button"
            aria-label="补记"
            :disabled="busy === it.id"
            @click="backfill(it)"
          >
            <AppIcon name="check" :size="20" />
          </button>
        </div>
      </article>
      <p class="hint">
        补记按当时剂量扣库存、计入完成率；漏服后补记算完成但不算按时。
      </p>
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

    <!-- 库存不足时二次确认：补记要真实扣库存，缺口不该被静默吞掉 -->
    <AppModal v-model="shortageOpen" title="库存不足">
      <p class="shortage-text">{{ shortageMsg }}</p>
      <p class="hint">
        仍然记为已完成吗？库存按现有批次扣到 0，差额不再补记；也可以先去「药品」里入库。
      </p>
      <template #footer>
        <AppButton variant="ghost" @click="shortageOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="busy !== null" @click="confirmShortage">
          仍然补记
        </AppButton>
      </template>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppButton from '../components/AppButton.vue'
import AppIcon from '../components/AppIcon.vue'
import AppModal from '../components/AppModal.vue'
import { dashboardApi, eventApi, prefsApi } from '../api/medcare'
import { ApiError } from '../api/request'
import type { Dashboard, DashboardItem } from '../api/types'
import { ui } from '../stores/ui'

/** 补录回溯天数：与 bridge 打卡页的 LOOKBACK_DAYS 保持同一量级 */
const BACKLOG_DAYS = 7

const data = ref<Dashboard | null>(null)
const loading = ref(false)
const busy = ref<number | null>(null)
const menuOpen = ref(false)
const menuItem = ref<DashboardItem | null>(null)

const today = todayStr()
const day = ref(today)
const isToday = computed(() => day.value === today)
const minDay = shiftDate(today, -30)
const maxDay = shiftDate(today, 7)

const backlog = ref<DashboardItem[]>([])
const shortageOpen = ref(false)
const shortageItem = ref<DashboardItem | null>(null)
const shortageMsg = ref('')

/** 补录开关（设置页控制，默认关闭）。关闭时只显示今天、不显示待补录区 */
const backfillOn = ref(false)

const groups = computed(() => data.value?.groups ?? [])
const counts = computed(
  () => data.value?.counts ?? { total: 0, done: 0, missed: 0, pending: 0, skipped: 0, overdue: 0 },
)
const percent = computed(() =>
  counts.value.total > 0 ? Math.round((counts.value.done / counts.value.total) * 100) : 0,
)

const dateLabel = computed(() => {
  const d = new Date(day.value + 'T00:00:00+08:00')
  const s = d.toLocaleDateString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    month: 'long',
    day: 'numeric',
    weekday: 'long',
  })
  return isToday.value ? `今天 · ${s}` : s
})

const summary = computed(() => {
  const c = counts.value
  const prefix = isToday.value ? '今天' : '当天'
  if (c.total === 0) return `${prefix}没有安排`
  const parts = [`共 ${c.total} 次`, `已完成 ${c.done}`]
  if (c.missed > 0) parts.push(`漏服 ${c.missed}`)
  if (c.pending > 0) parts.push(`待办 ${c.pending}`)
  return parts.join(' · ')
})

/** 本地日期 YYYY-MM-DD（浏览器的"今天"，与后端 local_date 语义一致）。 */
function todayStr() {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

/** 按 UTC 算术加减天数，避免夏令时/时区把日期算歪。 */
function shiftDate(iso: string, delta: number) {
  const [y, m, d] = iso.split('-').map(Number)
  const dt = new Date(Date.UTC(y, m - 1, d))
  dt.setUTCDate(dt.getUTCDate() + delta)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${dt.getUTCFullYear()}-${p(dt.getUTCMonth() + 1)}-${p(dt.getUTCDate())}`
}

function shiftDay(delta: number) {
  const next = shiftDate(day.value, delta)
  if (next < minDay || next > maxDay) return
  day.value = next
  void load()
}

function onPickDate(e: Event) {
  const v = (e.target as HTMLInputElement).value
  if (!v || v === day.value) return
  day.value = v
  void load()
}

function goToday() {
  if (isToday.value) return
  day.value = today
  void load()
}

function mmdd(iso: string) {
  return iso ? iso.slice(5).replace('-', '/') : '--/--'
}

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
    // 只有今天才省略 date，让后端走默认；其它日期显式带上
    data.value = await dashboardApi.get(isToday.value ? undefined : day.value)
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
  if (backfillOn.value) void loadBacklog()
  else backlog.value = []
}

/** 读补录开关。读不到一律当关闭——宁可少个入口，也不要默认放开误操作。 */
async function loadPrefs() {
  try {
    backfillOn.value = (await prefsApi.get()).prefs.backfill_enabled
  } catch {
    backfillOn.value = false
  }
  // 关掉补录后不留历史日期视图：否则页面停在过去，又没有补记按钮，很困惑
  if (!backfillOn.value) day.value = today
}

/**
 * 汇总最近 BACKLOG_DAYS 天的未完成用药。
 *
 * 日终结算（00:10）会把昨天的 pending 标成 missed，两者都能补记，
 * 所以这里两种状态一起收；正在查看的那天已经在主列表里，排除掉避免重复。
 */
async function loadBacklog() {
  if (!backfillOn.value) {
    backlog.value = []
    return
  }
  const days: string[] = []
  for (let i = 1; i <= BACKLOG_DAYS; i++) days.push(shiftDate(today, -i))
  const results = await Promise.all(
    days.map((d) => dashboardApi.get(d).catch(() => null)),
  )
  const out: DashboardItem[] = []
  for (const r of results) {
    if (!r) continue
    for (const it of r.items) {
      if (it.status !== 'pending' && it.status !== 'missed') continue
      if (it.local_date === day.value) continue
      out.push(it)
    }
  }
  // 越近越靠前；同一天按时间倒序
  out.sort((a, b) => b.scheduled_at.localeCompare(a.scheduled_at))
  backlog.value = out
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

/** 补记历史漏服：库存不足时弹确认，允许缺货记录。 */
async function backfill(it: DashboardItem) {
  busy.value = it.id
  try {
    const res = await eventApi.complete(it.id, {
      version: it.version,
      deduct_stock: true,
    })
    ui.toast(res.changed ? '已补记' : '这条已经记过了', res.changed ? 'ok' : 'info')
    await load()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'stock_shortage') {
      shortageItem.value = it
      shortageMsg.value = e.message
      shortageOpen.value = true
      return
    }
    ui.toast(e instanceof Error ? e.message : '补记失败', 'error')
  } finally {
    busy.value = null
  }
}

async function confirmShortage() {
  const it = shortageItem.value
  if (!it) return
  busy.value = it.id
  try {
    await eventApi.complete(it.id, {
      version: it.version,
      deduct_stock: true,
      allow_shortage: true,
    })
    shortageOpen.value = false
    ui.toast('已补记（库存不足，按 0 记）', 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '补记失败', 'error')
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

onMounted(async () => {
  await loadPrefs()
  await load()
})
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

.daynav {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 14px;
}
.daynav__btn {
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border-radius: 10px;
  font-size: 18px;
  line-height: 1;
  color: var(--muted);
  background: var(--surface);
  border: 1px solid var(--border);
}
.daynav__btn:disabled {
  opacity: 0.4;
}
.daynav__pick {
  flex: 1;
  min-width: 0;
}
.daynav__pick input {
  width: 100%;
  height: 36px;
  padding: 0 10px;
  border-radius: 10px;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink, inherit);
  background: var(--surface);
  border: 1px solid var(--border);
  font-family: inherit;
}
.daynav__today {
  height: 36px;
  padding: 0 12px;
  border-radius: 10px;
  font-size: 13px;
  font-weight: 600;
  color: var(--primary);
  background: var(--primary-soft);
}

.item--backlog {
  border-style: dashed;
  border-color: color-mix(in srgb, var(--warn) 40%, var(--border));
}

.hint {
  margin: 6px 0 0;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.6;
}

.shortage-text {
  margin: 0 0 8px;
  font-size: 14px;
  font-weight: 600;
  color: var(--danger);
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
