<template>
  <div class="page">
    <header class="head">
      <button class="back" type="button" aria-label="返回" @click="router.back()">
        <AppIcon name="undo" :size="18" />
      </button>
      <h1>{{ isEdit ? '编辑计划' : '新建计划' }}</h1>
    </header>

    <AppSelect v-model="form.medicine_id" label="药品" :options="medicineOptions" />

    <div class="grid2">
      <AppInput
        v-model="form.dose_amount"
        label="每次剂量"
        type="number"
        inputmode="decimal"
        placeholder="1"
      />
      <AppSelect v-model="form.dose_unit" label="单位" :options="UNIT_OPTIONS" />
    </div>

    <AppSelect v-model="form.frequency_type" label="频率" :options="freqOptions" />

    <div v-if="form.frequency_type === 'every_n_days'" class="grid2">
      <AppInput
        v-model="form.interval_days"
        label="间隔天数"
        type="number"
        inputmode="numeric"
        hint="每几天一次"
      />
      <div />
    </div>

    <div v-if="form.frequency_type === 'interval_hours'" class="grid2">
      <AppInput
        v-model="form.interval_hours"
        label="间隔小时"
        type="number"
        inputmode="numeric"
        hint="每几小时一次，按上次时间顺延"
      />
      <div />
    </div>

    <div v-if="form.frequency_type === 'weekly'" class="block">
      <span class="label">星期</span>
      <div class="chips">
        <button
          v-for="w in weekdays"
          :key="w.value"
          type="button"
          :class="{ active: form.weekdays.includes(w.value) }"
          @click="toggleWeekday(w.value)"
        >
          {{ w.label }}
        </button>
      </div>
    </div>

    <div v-if="form.frequency_type !== 'interval_hours'" class="block">
      <span class="label">用药时间点</span>
      <div class="chips">
        <button
          v-for="t in quickTimes"
          :key="t"
          type="button"
          :class="{ active: form.times.includes(t) }"
          @click="toggleTime(t)"
        >
          {{ t }}
        </button>
      </div>
      <div class="add-time">
        <input v-model="customTime" type="time" step="60" aria-label="添加时间点" />
        <AppButton size="sm" variant="soft" @click="addCustomTime">添加</AppButton>
      </div>
      <div v-if="form.times.length" class="chips selected">
        <button v-for="t in form.times" :key="t" type="button" class="selected-chip" @click="removeTime(t)">
          {{ t }} <span class="x">×</span>
        </button>
      </div>
      <p v-else class="hint">至少选一个时间点</p>
    </div>

    <div class="grid2">
      <AppInput v-model="form.start_date" label="开始日期" type="date" hint="留空表示从今天" />
      <AppInput v-model="form.end_date" label="结束日期" type="date" hint="留空表示长期" />
    </div>

    <label class="switch">
      <span>到点提醒</span>
      <input v-model="form.notifications_enabled" type="checkbox" />
    </label>

    <AppInput v-model="form.note" label="备注" placeholder="选填" />

    <p v-if="error" class="err">{{ error }}</p>

    <!-- 预览 -->
    <section v-if="isEdit" class="preview">
      <div class="preview-head">
        <span>未来 7 天预览</span>
        <AppButton size="sm" variant="ghost" :loading="previewing" @click="loadPreview">
          刷新
        </AppButton>
      </div>
      <p v-if="preview.length === 0" class="hint">还没有预览，点「刷新」看排程</p>
      <div v-else class="preview-list">
        <span v-for="p in preview" :key="p.at" class="preview-item">
          {{ p.date.slice(5) }} {{ p.time }}
        </span>
      </div>
    </section>

    <div class="actions">
      <AppButton variant="ghost" @click="router.back()">取消</AppButton>
      <AppButton variant="primary" :loading="saving" @click="save">保存</AppButton>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppIcon from '../components/AppIcon.vue'
import AppInput from '../components/AppInput.vue'
import AppSelect from '../components/AppSelect.vue'
import { DEFAULT_UNIT, UNIT_OPTIONS } from '../constants/units'
import { medicineApi, planApi } from '../api/medcare'
import type { Medicine } from '../api/types'
import { ui } from '../stores/ui'

const route = useRoute()
const router = useRouter()
const planId = computed(() => Number(route.params.id) || 0)
const isEdit = computed(() => planId.value > 0)

const meds = ref<Medicine[]>([])
const saving = ref(false)
const previewing = ref(false)
const error = ref('')
const customTime = ref('')

const form = reactive({
  medicine_id: 0 as number,
  dose_amount: '' as number | string,
  dose_unit: DEFAULT_UNIT,
  frequency_type: 'daily',
  interval_days: '' as number | string,
  interval_hours: '' as number | string,
  weekdays: [] as number[],
  times: [] as string[],
  start_date: '',
  end_date: '',
  notifications_enabled: true,
  note: '',
})

const preview = ref<{ at: string; date: string; time: string }[]>([])

const medicineOptions = computed(() =>
  meds.value.map((m) => ({ value: m.id, label: m.spec ? `${m.name}（${m.spec}）` : m.name })),
)

const freqOptions = [
  { value: 'daily', label: '每天' },
  { value: 'every_n_days', label: '每 N 天' },
  { value: 'weekly', label: '每周指定星期' },
  { value: 'interval_hours', label: '每 N 小时' },
]

const weekdays = [
  { value: 1, label: '周一' },
  { value: 2, label: '周二' },
  { value: 3, label: '周三' },
  { value: 4, label: '周四' },
  { value: 5, label: '周五' },
  { value: 6, label: '周六' },
  { value: 7, label: '周日' },
]

const quickTimes = ['08:00', '12:00', '18:00', '20:00', '22:00']

function toggleWeekday(v: number) {
  const i = form.weekdays.indexOf(v)
  if (i >= 0) form.weekdays.splice(i, 1)
  else form.weekdays.push(v)
}

function toggleTime(t: string) {
  const i = form.times.indexOf(t)
  if (i >= 0) form.times.splice(i, 1)
  else {
    form.times.push(t)
    form.times.sort()
  }
}

function addCustomTime() {
  const t = customTime.value.trim()
  if (!/^\d{2}:\d{2}$/.test(t)) {
    ui.toast('时间格式应为 HH:MM', 'error')
    return
  }
  if (!form.times.includes(t)) {
    form.times.push(t)
    form.times.sort()
  }
  customTime.value = ''
}

function removeTime(t: string) {
  const i = form.times.indexOf(t)
  if (i >= 0) form.times.splice(i, 1)
}

function num(v: number | string) {
  return typeof v === 'number' ? v : Number(v) || 0
}

async function loadMedicines() {
  try {
    const res = await medicineApi.list()
    meds.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载药品失败', 'error')
  }
}

async function loadPlan() {
  if (!isEdit.value) return
  try {
    const p = await planApi.get(planId.value)
    Object.assign(form, {
      medicine_id: p.medicine_id,
      dose_amount: p.dose_amount || '',
      dose_unit: p.dose_unit,
      frequency_type: p.frequency_type,
      interval_days: p.interval_days || '',
      interval_hours: p.interval_hours || '',
      weekdays: p.weekdays ?? [],
      times: p.times ?? [],
      start_date: p.start_date,
      end_date: p.end_date,
      notifications_enabled: p.notifications_enabled,
      note: p.note,
    })
    await loadPreview()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载计划失败', 'error')
  }
}

async function loadPreview() {
  if (!isEdit.value) return
  previewing.value = true
  try {
    const res = await planApi.preview(planId.value, 7)
    preview.value = res.times
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '预览失败', 'error')
  } finally {
    previewing.value = false
  }
}

async function save() {
  error.value = ''
  if (!form.medicine_id) {
    error.value = '请选择药品'
    return
  }
  if (num(form.dose_amount) <= 0) {
    error.value = '剂量必须大于 0'
    return
  }
  if (form.frequency_type !== 'interval_hours' && form.times.length === 0) {
    error.value = '请至少选择一个用药时间点'
    return
  }
  if (form.frequency_type === 'weekly' && form.weekdays.length === 0) {
    error.value = '请选择星期'
    return
  }
  if (form.frequency_type === 'every_n_days' && num(form.interval_days) <= 0) {
    error.value = '间隔天数必须大于 0'
    return
  }
  if (form.frequency_type === 'interval_hours' && num(form.interval_hours) <= 0) {
    error.value = '间隔小时必须大于 0'
    return
  }

  saving.value = true
  try {
    const payload = {
      medicine_id: form.medicine_id,
      dose_amount: num(form.dose_amount),
      dose_unit: form.dose_unit.trim(),
      frequency_type: form.frequency_type,
      interval_days: num(form.interval_days),
      interval_hours: num(form.interval_hours),
      weekdays: form.weekdays,
      times: form.times,
      start_date: form.start_date,
      end_date: form.end_date,
      notifications_enabled: form.notifications_enabled,
      note: form.note.trim(),
    }
    if (isEdit.value) {
      const res = await planApi.update(planId.value, { ...payload, reason: '页面编辑' })
      ui.toast(`已保存，重建 ${res.created_events} 条待办`, 'ok')
      await loadPreview()
    } else {
      await planApi.create(payload)
      ui.toast('计划已创建', 'ok')
      router.replace({ name: 'plans' })
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

onMounted(async () => {
  await loadMedicines()
  await loadPlan()
})
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 18px;
}
.back {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  background: var(--surface);
  border: 1px solid var(--border);
  color: var(--muted);
  flex: 0 0 auto;
}
h1 {
  margin: 0;
  font-size: 19px;
  font-weight: 700;
}

.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.block {
  margin-bottom: 14px;
}
.label {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 8px;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.chips button {
  min-height: 36px;
  padding: 0 14px;
  border-radius: 999px;
  background: var(--surface);
  border: 1px solid var(--border);
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
}
.chips button.active {
  background: var(--primary-soft);
  border-color: transparent;
  color: var(--primary);
}
.chips.selected {
  margin-top: 10px;
}
.selected-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--primary-soft) !important;
  color: var(--primary) !important;
  border-color: transparent !important;
}
.selected-chip .x {
  opacity: 0.6;
  font-size: 14px;
}

.add-time {
  display: flex;
  gap: 8px;
  margin-top: 10px;
}
.add-time input {
  flex: 1;
  min-height: 38px;
  padding: 0 12px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--text);
}

.hint {
  margin: 8px 0 0;
  font-size: 12px;
  color: var(--muted);
}

.switch {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: var(--tap);
  padding: 0 14px;
  margin-bottom: 14px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
  font-size: 14px;
}
.switch input {
  width: 20px;
  height: 20px;
  accent-color: var(--primary);
}

.err {
  margin: 0 0 12px;
  color: var(--danger);
  font-size: 13px;
}

.preview {
  margin-bottom: 16px;
  padding: 12px 14px;
  border-radius: var(--radius-lg);
  background: var(--surface);
  border: 1px solid var(--border);
}
.preview-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
}
.preview-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 10px;
}
.preview-item {
  padding: 3px 9px;
  border-radius: 999px;
  background: var(--surface-2);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.actions {
  display: flex;
  gap: 10px;
  margin-top: 8px;
}
.actions > :deep(*) {
  flex: 1;
}
</style>
