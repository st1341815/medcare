<template>
  <div class="heat">
    <div class="heat-scroll">
      <div class="heat-grid">
        <!-- 星期标签列 -->
        <div class="heat-dow">
          <span v-for="(d, i) in dowLabels" :key="i" class="dow">{{ d }}</span>
        </div>
        <!-- 每周一列 -->
        <div v-for="(week, wi) in weeks" :key="wi" class="heat-week">
          <span
            v-for="(cell, ci) in week"
            :key="ci"
            class="cell"
            :class="cellClass(cell)"
            :title="cellTitle(cell)"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { CalendarDay } from '../api/types'

const props = defineProps<{ days: CalendarDay[] }>()

const dowLabels = ['一', '', '三', '', '五', '', '日']

/** 把连续日期切成「周列」，第一列补齐到周一 */
const weeks = computed(() => {
  const days = props.days
  if (days.length === 0) return [] as (CalendarDay | null)[][]

  const first = new Date(days[0].date + 'T00:00:00+08:00')
  const dow = first.getDay() === 0 ? 7 : first.getDay() // 周一=1 … 周日=7
  const cells: (CalendarDay | null)[] = [
    ...Array.from({ length: dow - 1 }, () => null),
    ...days,
  ]
  // 末尾补齐，保证每天一行都满 7 格
  while (cells.length % 7 !== 0) cells.push(null)

  const out: (CalendarDay | null)[][] = []
  for (let i = 0; i < cells.length; i += 7) out.push(cells.slice(i, i + 7))
  return out
})

function cellClass(d: CalendarDay | null): string {
  if (!d) return 'blank'
  if (d.total === 0) return 'none'
  const settled = d.done + d.missed + d.skipped
  if (settled === 0) return 'pending' // 全是待办（今天还没过完）
  if (d.done === 0) return d.missed > 0 ? 'missed' : 'skipped'
  if (d.done === settled && d.partial === 0) return 'full'
  return 'partial'
}

function cellTitle(d: CalendarDay | null): string {
  if (!d) return ''
  if (d.total === 0) return `${d.date} · 无安排`
  const parts = [`${d.date}`, `服用 ${d.done}/${d.total}`]
  if (d.partial > 0) parts.push(`${d.partial} 次剂量不足`)
  if (d.missed > 0) parts.push(`${d.missed} 次漏服`)
  if (d.skipped > 0) parts.push(`${d.skipped} 次跳过`)
  if (d.pending > 0) parts.push(`${d.pending} 次待办`)
  return parts.join(' · ')
}
</script>

<style scoped>
.heat {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.heat-scroll {
  overflow-x: auto;
  padding-bottom: 2px;
}
.heat-grid {
  display: flex;
  /* 周列均分、列间自动拉开：整块随卡片宽度铺满，不再固定宽度 */
  justify-content: space-between;
  width: 100%;
}
.heat-dow {
  display: flex;
  flex-direction: column;
  gap: 3px;
  margin-right: 2px;
}
.dow {
  height: 12px;
  font-size: 9px;
  line-height: 12px;
  color: var(--muted);
  opacity: 0.7;
  width: 8px;
}
.heat-week {
  flex: 1 1 0;
  /* 列最宽 14px：再宽格子就变成大方块，热力图会显得笨重 */
  max-width: 14px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.cell {
  width: 100%;
  aspect-ratio: 1;
  border-radius: 3px;
  background: var(--surface-2);
  display: block;
}

/* 状态色 */
.cell.blank {
  background: transparent;
}
.cell.none {
  background: var(--surface-2);
}
.cell.full {
  background: var(--heat-full);
}
.cell.partial {
  background: var(--heat-partial);
}
.cell.missed {
  background: var(--heat-missed);
}
.cell.skipped {
  background: color-mix(in srgb, var(--muted) 35%, var(--surface-2));
}
.cell.pending {
  background: var(--primary-soft);
  border: 1px solid color-mix(in srgb, var(--primary) 40%, transparent);
}

</style>
