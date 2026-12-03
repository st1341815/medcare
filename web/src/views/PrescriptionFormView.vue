<template>
  <div class="page">
    <header class="head">
      <button class="back" type="button" aria-label="返回" @click="router.back()">
        <AppIcon name="undo" :size="18" />
      </button>
      <h1>开处方</h1>
      <div class="head-actions">
        <AppButton size="sm" variant="ghost" @click="openHistory">引用历史</AppButton>
        <AppButton size="sm" variant="soft" icon="plus" :loading="ocrLoading" @click="pickRx">
          {{ ocrLoading ? '识别中…' : '拍照识别' }}
        </AppButton>
        <input ref="rxFileRef" type="file" accept="image/jpeg,image/png,image/webp" hidden @change="onPickRx" />
      </div>
    </header>

    <p v-if="ocrHint" class="ocr-hint" :class="{ warn: ocrFailed }">{{ ocrHint }}</p>

    <p class="tip">
      处方里每种药会自动生成一条用药计划；疗程结束后系统会自动停掉计划，并推送一次通知。
    </p>

    <!-- 处方信息 -->
    <section class="block">
      <h2 class="block-title">处方信息</h2>
      <AppInput v-model="form.title" label="处方名称" placeholder="例如：12 月复诊处方（留空自动生成）" />
      <div class="grid2">
        <AppInput v-model="form.hospital" label="医院" placeholder="选填" />
        <AppInput v-model="form.department" label="科室" placeholder="选填" />
      </div>
      <div class="grid2">
        <AppInput v-model="form.doctor" label="医生" placeholder="选填" />
        <AppInput v-model="form.diagnosis" label="诊断" placeholder="选填" />
      </div>
      <div class="grid2">
        <AppInput v-model="form.start_date" label="开始日期" type="date" hint="留空为今天" />
        <AppInput v-model="form.end_date" label="结束日期" type="date" hint="留空为长期" />
      </div>
      <AppInput v-model="form.note" label="备注" placeholder="选填" />
    </section>

    <!-- 药品项 -->
    <section class="block">
      <div class="block-head">
        <h2 class="block-title">药品（{{ items.length }}）</h2>
        <AppButton size="sm" variant="soft" icon="plus" @click="addItem">添加药品</AppButton>
      </div>

      <div v-for="(it, idx) in items" :key="idx" class="item-card">
        <div class="item-head">
          <span class="item-no">{{ idx + 1 }}</span>
          <button
            type="button"
            class="item-remove"
            :disabled="items.length === 1"
            @click="removeItem(idx)"
          >
            移除
          </button>
        </div>

        <AppSelect
          v-model="it.medicine_id"
          label="药品"
          :options="medicineOptions"
          @update:model-value="onPickMedicine(it)"
        />

        <div class="grid2">
          <AppInput
            v-model="it.dose_amount"
            label="每次剂量"
            type="number"
            inputmode="decimal"
            placeholder="1"
          />
          <AppSelect v-model="it.dose_unit" label="单位" :options="UNIT_OPTIONS" />
        </div>

        <div class="grid2">
          <AppSelect v-model="it.frequency_type" label="频次" :options="freqOptions" />
          <div v-if="it.frequency_type === 'every_n_days'">
            <AppInput
              v-model="it.interval_days"
              label="间隔天数"
              type="number"
              inputmode="numeric"
              placeholder="2"
            />
          </div>
          <div v-else-if="it.frequency_type === 'interval_hours'">
            <AppInput
              v-model="it.interval_hours"
              label="间隔小时"
              type="number"
              inputmode="numeric"
              placeholder="8"
            />
          </div>
          <div v-else />
        </div>

        <div v-if="it.frequency_type !== 'interval_hours'" class="times-field">
          <span class="times-label">用药时间点</span>
          <div class="times-row">
            <input
              v-model="it.times"
              type="text"
              class="times-input"
              placeholder="08:00, 20:00"
            />
            <button type="button" class="quick" @click="it.times = '08:00, 20:00'">早/晚</button>
          </div>
          <span class="times-hint">多个时间用逗号分隔，24 小时制</span>
        </div>
      </div>
    </section>

    <p v-if="error" class="err">{{ error }}</p>

    <AppModal v-model="historyOpen" title="引用历史处方">
      <p class="hist-tip">
        选一张之前的处方，会把医院、科室、医生、诊断和药品用法复制过来；
        日期自动改成今天，药品和剂量可以再改。
      </p>
      <p v-if="historyLoading" class="hint">加载中…</p>
      <p v-else-if="history.length === 0" class="hint">还没有开过的处方</p>
      <div v-else class="hist-list">
        <button
          v-for="hp in history"
          :key="hp.id"
          type="button"
          class="hist-item"
          @click="applyHistory(hp)"
        >
          <div class="hist-head">
            <span class="hist-title">{{ hp.title }}</span>
            <span class="hist-tag" :class="`hist-tag--${hp.status}`">{{ statusText(hp.status) }}</span>
          </div>
          <div class="hist-meta">
            <span v-if="hp.hospital">{{ hp.hospital }}</span>
            <span v-if="hp.diagnosis">诊断：{{ hp.diagnosis }}</span>
            <span v-if="hp.doctor">{{ hp.doctor }} 医生</span>
          </div>
          <div class="hist-meds">
            {{ hp.items.map((i) => i.medicine_name || '未知药品').join('、') }}
          </div>
        </button>
      </div>
      <template #footer>
        <AppButton variant="ghost" @click="historyOpen = false">取消</AppButton>
      </template>
    </AppModal>

    <div class="actions">
      <AppButton variant="ghost" @click="router.back()">取消</AppButton>
      <AppButton variant="primary" :loading="saving" @click="save">保存并生成计划</AppButton>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppIcon from '../components/AppIcon.vue'
import AppInput from '../components/AppInput.vue'
import AppSelect from '../components/AppSelect.vue'
import AppModal from '../components/AppModal.vue'
import { DEFAULT_UNIT, UNIT_OPTIONS } from '../constants/units'
import { medicineApi, prescriptionApi } from '../api/medcare'
import type { PrescriptionItemInput } from '../api/medcare'
import type { Medicine, Prescription } from '../api/types'
import { ui } from '../stores/ui'

const router = useRouter()

interface ItemForm {
  medicine_id: number
  dose_amount: number | string
  dose_unit: string
  frequency_type: string
  interval_days: number | string
  interval_hours: number | string
  times: string
}

const meds = ref<Medicine[]>([])
const saving = ref(false)
const error = ref('')

// 处方笺拍照识别
const rxFileRef = ref<HTMLInputElement | null>(null)
const ocrLoading = ref(false)
const ocrHint = ref('')
const ocrFailed = ref(false)

// 引用历史处方
const historyOpen = ref(false)
const historyLoading = ref(false)
const history = ref<Prescription[]>([])

const form = reactive({
  title: '',
  hospital: '',
  department: '',
  doctor: '',
  diagnosis: '',
  start_date: todayStr(),
  end_date: '',
  note: '',
})

function todayStr() {
  return new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Shanghai' })
}

function blankItem(): ItemForm {
  return {
    medicine_id: 0,
    dose_amount: '',
    dose_unit: DEFAULT_UNIT,
    frequency_type: 'daily',
    interval_days: '',
    interval_hours: '',
    times: '08:00, 20:00',
  }
}

const items = ref<ItemForm[]>([blankItem()])

const medicineOptions = computed(() =>
  meds.value.map((m) => ({ value: m.id, label: m.spec ? `${m.name}（${m.spec}）` : m.name })),
)

const freqOptions = [
  { value: 'daily', label: '每天' },
  { value: 'every_n_days', label: '每 N 天' },
  { value: 'weekly', label: '每周' },
  { value: 'interval_hours', label: '每 N 小时' },
]

function onPickMedicine(it: ItemForm) {
  const m = meds.value.find((x) => x.id === it.medicine_id)
  if (m && !it.dose_unit) it.dose_unit = m.unit
}

function addItem() {
  items.value.push(blankItem())
}

function removeItem(idx: number) {
  if (items.value.length <= 1) return
  items.value.splice(idx, 1)
}

function num(v: number | string) {
  return typeof v === 'number' ? v : Number(v) || 0
}

/** 把 "08:00, 20:00" 解析成 ["08:00","20:00"]，顺手校验格式 */
function parseTimes(raw: string): string[] {
  const out: string[] = []
  for (const part of raw.split(/[,，\s]+/)) {
    const t = part.trim()
    if (!t) continue
    if (!/^\d{1,2}:\d{2}$/.test(t)) {
      throw new Error(`时间点「${t}」格式不对，应为 HH:MM`)
    }
    const [h, m] = t.split(':')
    const hh = String(Number(h)).padStart(2, '0')
    const mm = String(Number(m)).padStart(2, '0')
    if (Number(hh) > 23 || Number(mm) > 59) {
      throw new Error(`时间点「${t}」超出范围`)
    }
    const norm = `${hh}:${mm}`
    if (!out.includes(norm)) out.push(norm)
  }
  out.sort()
  return out
}

async function loadMedicines() {
  try {
    const res = await medicineApi.list()
    meds.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载药品失败', 'error')
  }
}

async function save() {
  error.value = ''
  const payloadItems: PrescriptionItemInput[] = []

  for (let i = 0; i < items.value.length; i++) {
    const it = items.value[i]
    const no = i + 1
    if (!it.medicine_id) {
      error.value = `第 ${no} 项还没选药品`
      return
    }
    if (num(it.dose_amount) <= 0) {
      error.value = `第 ${no} 项剂量必须大于 0`
      return
    }
    let times: string[] = []
    if (it.frequency_type !== 'interval_hours') {
      try {
        times = parseTimes(it.times)
      } catch (e) {
        error.value = `第 ${no} 项：${(e as Error).message}`
        return
      }
      if (times.length === 0) {
        error.value = `第 ${no} 项至少要填一个用药时间点`
        return
      }
    }
    payloadItems.push({
      medicine_id: it.medicine_id,
      dose_amount: num(it.dose_amount),
      dose_unit: it.dose_unit.trim(),
      frequency_type: it.frequency_type,
      interval_days: num(it.interval_days),
      interval_hours: num(it.interval_hours),
      times,
    })
  }

  saving.value = true
  try {
    const res = await prescriptionApi.create({
      title: form.title.trim(),
      hospital: form.hospital.trim(),
      department: form.department.trim(),
      doctor: form.doctor.trim(),
      diagnosis: form.diagnosis.trim(),
      start_date: form.start_date,
      end_date: form.end_date,
      note: form.note.trim(),
      items: payloadItems,
    })
    ui.toast(`处方已生成，排出 ${res.created_events} 条待办`, 'ok')
    router.replace({ name: 'prescriptions' })
  } catch (e) {
    error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

function statusText(s: string) {
  return s === 'active' ? '进行中' : s === 'voided' ? '已作废' : s === 'expired' ? '已结束' : s
}

async function openHistory() {
  historyOpen.value = true
  if (history.value.length > 0) return
  historyLoading.value = true
  try {
    // 作废的处方也能引用 —— 用法信息本身没错，只是那次作废了
    const res = await prescriptionApi.list()
    history.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '读取历史处方失败', 'error')
  } finally {
    historyLoading.value = false
  }
}

/** 把历史处方的抬头与药品项搬到当前表单，日期重置为今天。 */
function applyHistory(hp: Prescription) {
  form.hospital = hp.hospital
  form.department = hp.department
  form.doctor = hp.doctor
  form.diagnosis = hp.diagnosis
  form.note = hp.note
  // 标题跟着日期走，留空让后端按今天自动生成，避免沿用旧日期
  form.title = ''
  form.start_date = todayStr()
  form.end_date = ''

  items.value = hp.items.map((it) => ({
    medicine_id: it.medicine_id,
    dose_amount: it.dose_amount,
    dose_unit: it.dose_unit,
    frequency_type: it.frequency_type,
    interval_days: it.interval_days || '',
    interval_hours: it.interval_hours || '',
    times: it.times.length > 0 ? it.times.join(', ') : '08:00, 20:00',
  }))

  historyOpen.value = false
  // 引用的药若已归档，下拉里选不到，提醒一下
  const missing = hp.items.filter((it) => !meds.value.some((m) => m.id === it.medicine_id))
  if (missing.length > 0) {
    ui.toast(`已引用，但 ${missing.length} 种药已归档，请重新选择`, 'error')
  } else {
    ui.toast(`已引用「${hp.title}」的 ${hp.items.length} 种药`, 'ok')
  }
}

function pickRx() {
  rxFileRef.value?.click()
}

async function onPickRx(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  ocrLoading.value = true
  ocrHint.value = ''
  ocrFailed.value = false
  try {
    const res = await prescriptionApi.ocr(f)
    applyOCR(res)
  } catch (err) {
    ocrFailed.value = true
    const msg = err instanceof Error ? err.message : '识别失败'
    ocrHint.value = msg.includes('OCR') ? `自动识别不可用：${msg}` : `识别失败：${msg}`
  } finally {
    ocrLoading.value = false
  }
}

/** 把识别结果填进表单：抬头有值才覆盖，药品行整体替换。 */
function applyOCR(res: Awaited<ReturnType<typeof prescriptionApi.ocr>>) {
  const p = res.prescription
  if (p.hospital) form.hospital = p.hospital
  if (p.department) form.department = p.department
  if (p.doctor) form.doctor = p.doctor
  if (p.diagnosis) form.diagnosis = p.diagnosis
  if (p.date) form.start_date = p.date

  if (res.items.length > 0) {
    items.value = res.items.map((it) => {
      const matched = it.matched_medicine_id > 0 ? it.matched_medicine_id : 0
      return {
        medicine_id: matched,
        dose_amount: it.dose_amount || '',
        dose_unit: it.dose_unit || '',
        frequency_type: 'daily',
        interval_days: '',
        interval_hours: '',
        times: it.times.length > 0 ? it.times.join(', ') : '08:00, 20:00',
      } as ItemForm
    })
    const unmatched = res.items.filter((it) => it.matched_medicine_id === 0).length
    ocrHint.value = unmatched > 0
      ? `识别到 ${res.items.length} 种药，其中 ${unmatched} 种在药品档案里没匹配到，请手动选择`
      : `已识别 ${res.items.length} 种药并匹配到药品档案，请核对`
    ocrFailed.value = unmatched > 0
  } else {
    ocrHint.value = '识别到了抬头信息，但没找到药品行，请手动添加'
    ocrFailed.value = true
  }
}

onMounted(loadMedicines)
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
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
.hist-tip {
  margin: 0 0 12px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
}
.hist-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 55vh;
  overflow-y: auto;
}
.hist-item {
  display: block;
  width: 100%;
  padding: 11px 13px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--surface);
  text-align: left;
}
.hist-item:hover {
  background: var(--surface-2);
}
.hist-head {
  display: flex;
  align-items: center;
  gap: 8px;
  justify-content: space-between;
}
.hist-title {
  font-size: 14px;
  font-weight: 650;
  color: var(--text);
}
.hist-tag {
  flex: 0 0 auto;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: var(--surface-2);
  color: var(--muted);
}
.hist-tag--active {
  background: color-mix(in srgb, var(--ok) 14%, transparent);
  color: var(--ok);
}
.hist-tag--voided {
  background: color-mix(in srgb, var(--danger) 12%, transparent);
  color: var(--danger);
}
.hist-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 5px;
  font-size: 11.5px;
  color: var(--muted);
}
.hist-meds {
  margin-top: 6px;
  font-size: 12px;
  color: var(--primary);
  line-height: 1.5;
}
.head-actions {
  margin-left: auto;
}
.ocr-hint {
  margin: 0 0 12px;
  padding: 9px 12px;
  border-radius: var(--radius);
  background: var(--primary-soft);
  color: var(--primary);
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.6;
}
.ocr-hint.warn {
  background: color-mix(in srgb, var(--warn) 14%, transparent);
  color: var(--warn);
}
.tip {
  margin: 0 0 16px;
  padding: 10px 12px;
  border-radius: var(--radius);
  background: var(--surface-2);
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
}
.block {
  margin-bottom: 18px;
}
.block-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}
.block-title {
  margin: 0 0 10px;
  font-size: 13px;
  font-weight: 700;
  color: var(--muted);
  letter-spacing: 0.03em;
}
.block-head .block-title {
  margin: 0;
}
.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.item-card {
  padding: 12px 14px;
  margin-bottom: 10px;
  border-radius: var(--radius-lg);
  background: var(--surface);
  border: 1px solid var(--border);
}
.item-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}
.item-no {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border-radius: 7px;
  background: var(--primary-soft);
  color: var(--primary);
  font-size: 12px;
  font-weight: 700;
}
.item-remove {
  min-height: 28px;
  padding: 0 10px;
  border-radius: 7px;
  background: transparent;
  color: var(--danger);
  font-size: 12px;
  font-weight: 600;
}
.item-remove:disabled {
  opacity: 0.35;
}
.times-field {
  margin-top: 4px;
}
.times-label {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 6px;
}
.times-row {
  display: flex;
  gap: 8px;
}
.times-input {
  flex: 1;
  min-height: var(--tap);
  padding: 0 14px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  outline: none;
}
.times-input:focus {
  border-color: var(--primary);
}
.quick {
  min-height: var(--tap);
  padding: 0 12px;
  border-radius: var(--radius);
  background: var(--surface-2);
  color: var(--muted);
  font-size: 12px;
  font-weight: 600;
}
.times-hint {
  display: block;
  margin-top: 5px;
  font-size: 11px;
  color: var(--muted);
}
.err {
  margin: 0 0 12px;
  color: var(--danger);
  font-size: 13px;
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
