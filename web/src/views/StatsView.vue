<template>
  <div class="page">
    <header class="head">
      <h1>统计</h1>
      <div class="ranges">
        <button
          v-for="r in ranges"
          :key="r.days"
          type="button"
          :class="{ active: days === r.days }"
          @click="setDays(r.days)"
        >
          {{ r.label }}
        </button>
      </div>
    </header>

    <p v-if="loading && !ov" class="empty">加载中…</p>

    <template v-else-if="ov">
      <section class="cards">
        <div class="stat-card">
          <strong>{{ pct(ov.completion_rate) }}</strong>
          <span>完成率</span>
        </div>
        <div class="stat-card">
          <strong>{{ pct(ov.on_time_rate) }}</strong>
          <span>按时率</span>
        </div>
        <div class="stat-card">
          <strong :class="{ warn: ov.missed_days > 0 }">{{ ov.missed_days }}</strong>
          <span>漏服天数</span>
        </div>
        <div class="stat-card">
          <strong class="ok">{{ ov.clean_streak_days }}</strong>
          <span>连续无漏服</span>
        </div>
      </section>

      <p class="defs">
        {{ ov.definitions?.completion_rate }}；{{ ov.definitions?.on_time_rate }}
      </p>

      <AppCard title="用药热力图">
        <div class="heat-head">
          <span class="heat-hint">最近 365 天（与上方统计范围无关）</span>
          <div class="heat-legend">
            <span class="lg"><i class="lg-dot lg-dot--full" />全部服用</span>
            <span class="lg"><i class="lg-dot lg-dot--partial" />部分服用</span>
            <span class="lg"><i class="lg-dot lg-dot--missed" />未服用</span>
          </div>
        </div>
        <HeatmapCalendar :days="calendar" />
      </AppCard>

      <AppCard title="完成趋势">
        <div class="trend">
          <div v-for="p in trend" :key="p.date" class="bar-wrap" :title="`${p.date} 完成 ${p.done}/${p.total}`">
            <div class="bar" :style="{ height: Math.max(2, p.rate * 100) + '%' }" :class="{ dim: p.total === 0 }" />
          </div>
        </div>
        <div class="trend-axis">
          <span>{{ trend[0]?.date.slice(5) }}</span>
          <span>{{ trend[trend.length - 1]?.date.slice(5) }}</span>
        </div>
      </AppCard>

      <AppCard title="按时段">
        <div v-for="r in bd.by_slot" :key="r.key" class="dist-row">
          <span class="dist-label">{{ r.label }}</span>
          <div class="dist-bar"><i :style="{ width: pct(r.rate) }" /></div>
          <span class="dist-num tabular">{{ r.done }}/{{ r.total }}</span>
        </div>
      </AppCard>

      <AppCard title="按药品">
        <p v-if="bd.by_medicine.length === 0" class="empty">区间内没有记录</p>
        <div v-for="r in bd.by_medicine" :key="r.key" class="dist-row">
          <span class="dist-label">{{ r.label }}</span>
          <div class="dist-bar"><i :style="{ width: pct(r.rate) }" /></div>
          <span class="dist-num tabular">{{ r.done }}/{{ r.total }}</span>
        </div>
      </AppCard>

      <AppCard title="库存风险">
        <p v-if="stock.low_stock.length === 0 && stock.expiring.length === 0" class="ok-line">
          库存都还够用
        </p>
        <div v-for="s in stock.low_stock" :key="`low-${s.medicine_id}`" class="risk">
          <span class="risk-name">{{ s.name }}</span>
          <span class="risk-tag warn">库存 {{ fmtQty(s.stock) }} ≤ {{ fmtQty(s.threshold) }}</span>
        </div>
        <div v-for="e in stock.expiring" :key="`exp-${e.batch_id}`" class="risk">
          <span class="risk-name">{{ e.medicine_name }}</span>
          <span class="risk-tag" :class="e.expired ? 'danger' : 'warn'">
            {{ e.expired ? '已过期' : `剩 ${e.days_left} 天` }} · {{ e.expiry_date }}
          </span>
        </div>
      </AppCard>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AppCard from '../components/AppCard.vue'
import HeatmapCalendar from '../components/HeatmapCalendar.vue'
import { dashboardApi, statsApi } from '../api/medcare'
import type { CalendarDay, StatsOverview } from '../api/types'
import { ui } from '../stores/ui'

const days = ref(30)
const ranges = [
  { days: 7, label: '7 天' },
  { days: 30, label: '30 天' },
  { days: 90, label: '90 天' },
]

const loading = ref(false)
const ov = ref<StatsOverview | null>(null)
const calendar = ref<CalendarDay[]>([])
const trend = ref<{ date: string; total: number; done: number; missed: number; rate: number }[]>([])
const bd = ref<{
  by_medicine: { key: string; label: string; total: number; done: number; missed: number; skipped: number; rate: number }[]
  by_slot: { key: string; label: string; total: number; done: number; missed: number; skipped: number; rate: number }[]
  by_weekday: { key: string; label: string; total: number; done: number; missed: number; skipped: number; rate: number }[]
}>({ by_medicine: [], by_slot: [], by_weekday: [] })
const stock = ref<{
  total_medicines: number
  total_batches: number
  low_stock: { medicine_id: number; name: string; stock: number; threshold: number }[]
  expiring: {
    medicine_id: number
    medicine_name: string
    batch_id: number
    batch_no: string
    expiry_date: string
    quantity: number
    days_left: number
    expired: boolean
  }[]
  expired_batches: number
}>({ total_medicines: 0, total_batches: 0, low_stock: [], expiring: [], expired_batches: 0 })

function pct(v: number) {
  return `${Math.round(v * 100)}%`
}

function fmtQty(v: number) {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, '')
}

async function load() {
  loading.value = true
  try {
    const to = new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Shanghai' })
    const from = new Date(Date.now() - (days.value - 1) * 86400000).toLocaleDateString('sv-SE', {
      timeZone: 'Asia/Shanghai',
    })
    // 热力图固定看最近 365 天，与上方的 7/30/90 天范围无关 ——
    // 它的用途是「看长期的用药习惯」，不是看某段时期的明细。
    const heatTo = new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Shanghai' })
    const heatFrom = new Date(Date.now() - 364 * 86400000).toLocaleDateString('sv-SE', {
      timeZone: 'Asia/Shanghai',
    })

    const [o, t, b, s, cal] = await Promise.all([
      statsApi.overview(from, to),
      statsApi.trend(from, to),
      statsApi.breakdown(from, to),
      statsApi.stock(),
      dashboardApi.calendar(heatFrom, heatTo),
    ])
    ov.value = o
    trend.value = t.points
    bd.value = b
    stock.value = s
    calendar.value = cal.days
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载统计失败', 'error')
  } finally {
    loading.value = false
  }
}

function setDays(d: number) {
  days.value = d
  load()
}

onMounted(load)
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}
h1 {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
}
.ranges {
  display: flex;
  gap: 4px;
  padding: 4px;
  border-radius: 999px;
  background: var(--surface-2);
}
.ranges button {
  min-height: 30px;
  padding: 0 12px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  color: var(--muted);
}
.ranges button.active {
  background: var(--surface);
  color: var(--text);
}

.cards {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
  margin-bottom: 10px;
}
@media (min-width: 640px) {
  .cards {
    grid-template-columns: repeat(4, 1fr);
  }
}
.stat-card {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 14px;
  border-radius: var(--radius-lg);
  background: var(--surface);
  border: 1px solid var(--border);
}
.stat-card strong {
  font-size: 26px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.stat-card strong.warn {
  color: var(--warn);
}
.stat-card strong.ok {
  color: var(--ok);
}
.stat-card span {
  font-size: 12px;
  color: var(--muted);
}

/* 说明文字与图例同一行：左侧是范围说明，右侧是色块图例 */
.heat-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}
.heat-hint {
  font-size: 11px;
  line-height: 1.6;
  color: var(--muted);
}
.heat-legend {
  display: flex;
  gap: 12px;
  font-size: 11px;
  color: var(--muted);
}
.lg {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;
}
.lg-dot {
  display: block;
  width: 10px;
  height: 10px;
  border-radius: 3px;
}
.lg-dot--full {
  background: var(--heat-full);
}
.lg-dot--partial {
  background: var(--heat-partial);
}
.lg-dot--missed {
  background: var(--heat-missed);
}

.defs {
  margin: 0 0 16px;
  font-size: 11px;
  line-height: 1.6;
  color: var(--muted);
}

.trend {
  display: flex;
  align-items: flex-end;
  gap: 2px;
  height: 90px;
  padding-top: 6px;
}
.bar-wrap {
  flex: 1;
  height: 100%;
  display: flex;
  align-items: flex-end;
  min-width: 2px;
}
.bar {
  width: 100%;
  border-radius: 3px 3px 0 0;
  background: var(--primary);
  transition: height 0.3s ease;
}
.bar.dim {
  background: var(--surface-2);
}
.trend-axis {
  display: flex;
  justify-content: space-between;
  margin-top: 6px;
  font-size: 11px;
  color: var(--muted);
}

.dist-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 5px 0;
}
.dist-label {
  flex: 0 0 88px;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dist-bar {
  flex: 1;
  height: 8px;
  border-radius: 999px;
  background: var(--surface-2);
  overflow: hidden;
}
.dist-bar i {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--primary);
  transition: width 0.35s ease;
}
.dist-num {
  flex: 0 0 auto;
  font-size: 12px;
  color: var(--muted);
}

.risk {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 0;
  border-bottom: 1px solid var(--border);
}
.risk:last-child {
  border-bottom: none;
}
.risk-name {
  font-size: 14px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.risk-tag {
  flex: 0 0 auto;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
}
.risk-tag.warn {
  background: color-mix(in srgb, var(--warn) 16%, transparent);
  color: var(--warn);
}
.risk-tag.danger {
  background: color-mix(in srgb, var(--danger) 14%, transparent);
  color: var(--danger);
}
.ok-line {
  margin: 0;
  font-size: 13px;
  color: var(--ok);
}
.empty {
  margin: 32px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}
</style>
