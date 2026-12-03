<template>
  <div v-if="medicine" class="page">
    <header class="head">
      <button class="back" type="button" aria-label="返回" @click="router.back()">
        <AppIcon name="undo" :size="18" />
      </button>
      <div v-if="medicine.has_image" class="head-thumb">
        <img :src="medicineImageUrl(medicine.id, medicine.updated_at)" alt="" />
      </div>
      <div class="title">
        <h1>{{ medicine.name }}</h1>
        <p class="sub">
          <span v-if="medicine.spec">{{ medicine.spec }}</span>
          <span v-if="medicine.category" class="tag">{{ medicine.category }}</span>
          <span v-if="medicine.archived" class="tag">已归档</span>
        </p>
      </div>
      <AppButton size="sm" variant="ghost" @click="formOpen = true">编辑</AppButton>
      <AppButton v-if="medicine.archived" size="sm" variant="soft" @click="askRestore">
        恢复
      </AppButton>
      <AppButton v-else size="sm" variant="danger" @click="askArchive">归档</AppButton>
    </header>

    <div class="stockbar">
      <div class="stock-num">
        <strong :class="{ low: medicine.low_stock }">{{ fmtQty(medicine.stock_quantity) }}</strong>
        <span>{{ medicine.unit || '单位' }}</span>
      </div>
      <AppButton size="sm" icon="plus" variant="primary" @click="openStockIn">入库</AppButton>
      <AppButton size="sm" variant="ghost" @click="openOps">出库/调整</AppButton>
    </div>

    <nav class="tabs">
      <button
        v-for="t in tabs"
        :key="t.key"
        type="button"
        :class="{ active: tab === t.key }"
        @click="switchTab(t.key)"
      >
        {{ t.label }}
      </button>
    </nav>

    <!-- 基本信息 -->
    <section v-if="tab === 'info'" class="panel">
      <dl class="kv">
        <div><dt>通用名</dt><dd>{{ medicine.generic_name || '—' }}</dd></div>
        <div><dt>规格</dt><dd>{{ medicine.spec || '—' }}</dd></div>
        <div><dt>制药厂</dt><dd>{{ medicine.manufacturer || '—' }}</dd></div>
        <div><dt>剂型 / 途径</dt><dd>{{ medicine.form || '—' }} / {{ medicine.route || '—' }}</dd></div>
        <div><dt>计量单位</dt><dd>{{ medicine.unit || '—' }}</dd></div>
        <div><dt>每包装含量</dt><dd>{{ medicine.per_pack_qty ? fmtQty(medicine.per_pack_qty) : '未设置' }}</dd></div>
        <div><dt>低库存阈值</dt><dd>{{ medicine.low_stock_threshold ? fmtQty(medicine.low_stock_threshold) : '未设置' }}</dd></div>
        <div><dt>临期预警</dt><dd>{{ medicine.expiry_warn_days ? `${medicine.expiry_warn_days} 天` : '未设置' }}</dd></div>
        <div><dt>备注</dt><dd>{{ medicine.note || '—' }}</dd></div>
      </dl>
    </section>

    <!-- 库存批次 -->
    <section v-else-if="tab === 'stock'" class="panel">
      <p v-if="batches.length === 0" class="empty">还没有批次，先入库一次</p>
      <div v-for="b in batches" :key="b.id" class="batch" :class="{ expired: b.expired }">
        <div class="batch-main">
          <div class="batch-line">
            <span class="batch-no">{{ b.batch_no || '无批号' }}</span>
            <span v-if="b.expired" class="tag tag--danger">已过期</span>
            <span v-else-if="b.expiring_soon" class="tag tag--warn">临期</span>
            <span v-if="b.source" class="tag">{{ sourceLabel(b.source) }}</span>
          </div>
          <div class="batch-meta">
            <span v-if="b.expiry_date">有效期至 {{ b.expiry_date }}</span>
            <span v-else>无有效期</span>
            <span v-if="b.supplier">{{ b.supplier }}</span>
          </div>
        </div>
        <div class="batch-qty">
          <strong>{{ fmtQty(b.quantity_remaining) }}</strong>
          <span>{{ medicine.unit }}</span>
        </div>
        <div class="row-ops">
          <button type="button" @click="openBatchEdit(b)">编辑</button>
          <button type="button" class="danger" @click="askDeleteBatch(b)">删除</button>
        </div>
      </div>
    </section>

    <!-- 出入库明细 -->
    <section v-else class="panel">
      <p v-if="movements.length === 0" class="empty">还没有出入库记录</p>
      <div v-for="mv in movements" :key="mv.id" class="mv">
        <div class="mv-left">
          <span class="mv-type" :class="`mv-type--${mv.type}`">{{ moveLabel(mv.type) }}</span>
          <span class="mv-reason">{{ mv.reason || '—' }}</span>
        </div>
        <div class="mv-right">
          <strong :class="mv.quantity_delta >= 0 ? 'up' : 'down'">
            {{ mv.quantity_delta > 0 ? '+' : '' }}{{ fmtQty(mv.quantity_delta) }}
          </strong>
          <span class="mv-after">结余 {{ fmtQty(mv.quantity_after) }}</span>
          <span class="mv-time">{{ shortTime(mv.created_at) }}</span>
          <button type="button" class="mv-del" @click="askDeleteMovement(mv)">删除</button>
        </div>
      </div>
    </section>

    <!-- 编辑批次 -->
    <AppModal v-model="batchOpen" title="编辑批次">
      <AppInput v-model="batchForm.batch_no" label="批号" placeholder="选填" />
      <div class="grid2">
        <AppInput v-model="batchForm.expiry_date" label="有效期" type="date" />
        <AppInput
          v-model="batchForm.quantity"
          :label="`数量（${medicine.unit || '单位'}）`"
          type="number"
          inputmode="decimal"
          hint="改数量会生成一条调整记录"
        />
      </div>
      <AppInput v-model="batchForm.supplier" label="供应商" placeholder="选填" />
      <template #footer>
        <AppButton variant="ghost" @click="batchOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="batchSaving" @click="saveBatch">保存</AppButton>
      </template>
    </AppModal>

    <!-- 通用确认 -->
    <AppModal v-model="confirmOpen" :title="confirmTitle">
      <p class="confirm-text">{{ confirmText }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="confirmOpen = false">取消</AppButton>
        <AppButton variant="danger" @click="doConfirm">{{ confirmOk }}</AppButton>
      </template>
    </AppModal>

    <!-- 入库 -->
    <AppModal v-model="stockInOpen" title="入库" :wide="true">
      <div class="mode">
        <button type="button" :class="{ active: mode === 'pack' }" @click="mode = 'pack'">按盒</button>
        <button type="button" :class="{ active: mode === 'qty' }" @click="mode = 'qty'">按数量</button>
      </div>

      <div v-if="mode === 'pack'" class="grid2">
        <AppInput v-model="inForm.packs" label="包装数" type="number" inputmode="decimal" placeholder="2" />
        <AppInput
          v-model="inForm.per_pack"
          label="每包装含量"
          type="number"
          inputmode="decimal"
          :hint="medicine.per_pack_qty ? '默认取药品档案' : '该药品档案未设置，请手动填'"
        />
      </div>
      <AppInput
        v-else
        v-model="inForm.quantity"
        :label="`数量（${medicine.unit || '单位'}）`"
        type="number"
        inputmode="decimal"
      />

      <p v-if="mode === 'pack' && totalQty > 0" class="convert">
        {{ inForm.packs }} 盒 × {{ perPack }} {{ medicine.unit }} =
        <strong>{{ fmtQty(totalQty) }} {{ medicine.unit }}</strong>
      </p>

      <div class="grid2">
        <AppInput v-model="inForm.batch_no" label="批号" placeholder="选填" />
        <AppInput v-model="inForm.expiry_date" label="有效期" type="date" />
      </div>
      <div class="grid2">
        <AppInput v-model="inForm.supplier" label="供应商" placeholder="选填" />
        <AppSelect v-model="inForm.source" label="来源" :options="sourceOptions" />
      </div>

      <p v-if="opError" class="err">{{ opError }}</p>

      <template #footer>
        <AppButton variant="ghost" @click="stockInOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="saving" @click="doStockIn">确认入库</AppButton>
      </template>
    </AppModal>

    <!-- 出库 / 调整 -->
    <AppModal v-model="opsOpen" title="库存操作">
      <AppSelect v-model="opForm.type" label="操作" :options="opOptions" />
      <AppInput
        v-model="opForm.qty"
        :label="opForm.type === 'adjust' ? `调整为（${medicine.unit}）` : `数量（${medicine.unit}）`"
        type="number"
        inputmode="decimal"
      />
      <AppInput v-model="opForm.reason" label="原因" placeholder="选填，例如：打翻丢弃" />
      <p v-if="opError" class="err">{{ opError }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="opsOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="saving" @click="doOps">确认</AppButton>
      </template>
    </AppModal>

    <MedicineForm v-model="formOpen" :medicine="medicine" @saved="load" />
  </div>

  <p v-else class="empty">加载中…</p>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppIcon from '../components/AppIcon.vue'
import AppInput from '../components/AppInput.vue'
import AppModal from '../components/AppModal.vue'
import AppSelect from '../components/AppSelect.vue'
import MedicineForm from '../components/MedicineForm.vue'
import { medicineApi, medicineImageUrl } from '../api/medcare'
import type { Batch, Medicine, StockMovement } from '../api/types'
import { ui } from '../stores/ui'

const route = useRoute()
const router = useRouter()
const id = Number(route.params.id)

const medicine = ref<Medicine | null>(null)
const batches = ref<Batch[]>([])
const movements = ref<StockMovement[]>([])
const tab = ref<'info' | 'stock' | 'flows'>('info')
const formOpen = ref(false)

// 批次编辑
const batchOpen = ref(false)
const batchSaving = ref(false)
const editingBatch = ref<Batch | null>(null)
const batchForm = reactive({
  batch_no: '',
  expiry_date: '',
  supplier: '',
  quantity: '' as number | string,
})

// 通用确认弹层
const confirmOpen = ref(false)
const confirmTitle = ref('')
const confirmText = ref('')
const confirmOk = ref('确认')
let confirmHandler: (() => Promise<void>) | null = null

const tabs = [
  { key: 'info' as const, label: '基本信息' },
  { key: 'stock' as const, label: '库存批次' },
  { key: 'flows' as const, label: '出入库' },
]

const sourceOptions = [
  { value: 'pharmacy', label: '药店购买' },
  { value: 'hospital', label: '医院开具' },
  { value: 'other', label: '其他' },
]

const opOptions = [
  { value: 'out', label: '出库（丢弃/消耗）' },
  { value: 'adjust', label: '调整库存总量' },
]

const stockInOpen = ref(false)
const opsOpen = ref(false)
const saving = ref(false)
const opError = ref('')
const mode = ref<'pack' | 'qty'>('pack')

const inForm = reactive({
  packs: '' as number | string,
  per_pack: '' as number | string,
  quantity: '' as number | string,
  batch_no: '',
  expiry_date: '',
  supplier: '',
  source: 'pharmacy',
})

const opForm = reactive({
  type: 'out',
  qty: '' as number | string,
  reason: '',
})

function num(v: number | string) {
  return typeof v === 'number' ? v : Number(v) || 0
}

const perPack = computed(() => num(inForm.per_pack) || medicine.value?.per_pack_qty || 0)
const totalQty = computed(() => {
  const p = num(inForm.packs)
  return p > 0 && perPack.value > 0 ? p * perPack.value : 0
})

async function load() {
  try {
    const res = await medicineApi.get(id)
    medicine.value = res.medicine
    batches.value = res.batches
    if (tab.value === 'flows') await loadMovements()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  }
}

async function loadMovements() {
  try {
    const res = await medicineApi.movements(id, 100)
    movements.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载流水失败', 'error')
  }
}

async function switchTab(k: 'info' | 'stock' | 'flows') {
  tab.value = k
  if (k === 'flows') await loadMovements()
}

function askConfirm(title: string, text: string, okText: string, handler: () => Promise<void>) {
  confirmTitle.value = title
  confirmText.value = text
  confirmOk.value = okText
  confirmHandler = handler
  confirmOpen.value = true
}

async function doConfirm() {
  const h = confirmHandler
  confirmHandler = null
  confirmOpen.value = false
  if (!h) return
  try {
    await h()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '操作失败', 'error')
  }
}

function openBatchEdit(b: Batch) {
  editingBatch.value = b
  batchForm.batch_no = b.batch_no
  batchForm.expiry_date = b.expiry_date
  batchForm.supplier = b.supplier
  batchForm.quantity = b.quantity_remaining
  batchOpen.value = true
}

async function saveBatch() {
  if (!editingBatch.value) return
  batchSaving.value = true
  try {
    const res = await medicineApi.updateBatch(id, editingBatch.value.id, {
      batch_no: batchForm.batch_no.trim(),
      expiry_date: batchForm.expiry_date,
      supplier: batchForm.supplier.trim(),
      quantity: num(batchForm.quantity),
    })
    batchOpen.value = false
    ui.toast(`批次已保存，当前库存 ${fmtQty(res.stock_quantity)}`, 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '保存失败', 'error')
  } finally {
    batchSaving.value = false
  }
}

function askDeleteBatch(b: Batch) {
  const unit = medicine.value?.unit ?? ''
  askConfirm(
    '删除批次',
    `确定删除批次「${b.batch_no || '无批号'}」吗？剩余 ${fmtQty(b.quantity_remaining)} ${unit} 会从库存中扣除，并记一条「删除批次」流水。已被用药记录引用的批次不能删除。`,
    '确认删除',
    async () => {
      const res = await medicineApi.deleteBatch(id, b.id)
      ui.toast(`已删除，当前库存 ${fmtQty(res.stock_quantity)}`, 'ok')
      await load()
    },
  )
}

function askDeleteMovement(mv: StockMovement) {
  askConfirm(
    '删除记录',
    `确定删除这条「${moveLabel(mv.type)}」记录吗？只删除这条流水，不影响当前库存。`,
    '确认删除',
    async () => {
      await medicineApi.deleteMovement(id, mv.id)
      ui.toast('记录已删除', 'ok')
      await loadMovements()
    },
  )
}

function askArchive() {
  askConfirm(
    '归档药品',
    `归档后「${medicine.value?.name ?? ''}」会从药品列表隐藏，库存、批次与历史记录都保留。确定归档吗？`,
    '确认归档',
    async () => {
      await medicineApi.archive(id)
      ui.toast('已归档', 'ok')
      router.replace({ name: 'medicines' })
    },
  )
}

function askRestore() {
  askConfirm(
    '恢复药品',
    `把「${medicine.value?.name ?? ''}」恢复到药品列表？库存、批次与历史记录都还在。`,
    '确认恢复',
    async () => {
      await medicineApi.restore(id)
      ui.toast('已恢复', 'ok')
      await load()
    },
  )
}

function openStockIn() {
  opError.value = ''
  mode.value = medicine.value?.per_pack_qty ? 'pack' : 'qty'
  inForm.packs = ''
  inForm.per_pack = medicine.value?.per_pack_qty || ''
  inForm.quantity = ''
  inForm.batch_no = ''
  inForm.expiry_date = ''
  inForm.supplier = ''
  inForm.source = 'pharmacy'
  stockInOpen.value = true
}

function openOps() {
  opError.value = ''
  opForm.type = 'out'
  opForm.qty = ''
  opForm.reason = ''
  opsOpen.value = true
}

async function doStockIn() {
  opError.value = ''
  saving.value = true
  try {
    const payload =
      mode.value === 'pack'
        ? {
            packs: num(inForm.packs),
            per_pack: num(inForm.per_pack),
            batch_no: inForm.batch_no.trim(),
            expiry_date: inForm.expiry_date,
            supplier: inForm.supplier.trim(),
            source: inForm.source,
          }
        : {
            quantity: num(inForm.quantity),
            batch_no: inForm.batch_no.trim(),
            expiry_date: inForm.expiry_date,
            supplier: inForm.supplier.trim(),
            source: inForm.source,
          }
    const res = await medicineApi.stockIn(id, payload)
    stockInOpen.value = false
    ui.toast(`已入库，当前库存 ${fmtQty(res.stock_quantity)}`, 'ok')
    await load()
  } catch (e) {
    opError.value = e instanceof Error ? e.message : '入库失败'
  } finally {
    saving.value = false
  }
}

async function doOps() {
  opError.value = ''
  const qty = num(opForm.qty)
  if (qty < 0) {
    opError.value = '数量不能为负'
    return
  }
  saving.value = true
  try {
    if (opForm.type === 'adjust') {
      const res = await medicineApi.adjust(id, qty, opForm.reason.trim())
      ui.toast(`库存已调整为 ${fmtQty(res.stock_quantity)}`, 'ok')
    } else {
      const res = await medicineApi.stockOut(id, qty, opForm.reason.trim())
      ui.toast(`已出库，当前库存 ${fmtQty(res.stock_quantity)}`, 'ok')
    }
    opsOpen.value = false
    await load()
  } catch (e) {
    opError.value = e instanceof Error ? e.message : '操作失败'
  } finally {
    saving.value = false
  }
}

function fmtQty(v: number) {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, '')
}

function sourceLabel(s: string) {
  return sourceOptions.find((o) => o.value === s)?.label ?? s
}

function moveLabel(t: string) {
  const map: Record<string, string> = {
    in: '入库',
    out: '出库',
    adjust: '调整',
    stocktake: '盘点',
    discard: '丢弃',
  }
  return map[t] ?? t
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

onMounted(load)
</script>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: 14px;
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
.head-thumb {
  flex: 0 0 auto;
  width: 48px;
  height: 48px;
  border-radius: 10px;
  overflow: hidden;
  background: var(--surface-2);
}
.head-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.title {
  flex: 1;
  min-width: 0;
}
h1 {
  margin: 0 0 4px;
  font-size: 19px;
  font-weight: 700;
  word-break: break-word;
}
.sub {
  margin: 0;
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  align-items: center;
  font-size: 12px;
  color: var(--muted);
}
.tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface-2);
  font-size: 11px;
  font-weight: 600;
}
.tag--warn {
  background: color-mix(in srgb, var(--warn) 16%, transparent);
  color: var(--warn);
}
.tag--danger {
  background: color-mix(in srgb, var(--danger) 14%, transparent);
  color: var(--danger);
}

.stockbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px;
  margin-bottom: 14px;
  border-radius: var(--radius-lg);
  background: var(--surface);
  border: 1px solid var(--border);
}
.stock-num {
  flex: 1;
  display: flex;
  align-items: baseline;
  gap: 6px;
}
.stock-num strong {
  font-size: 26px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.stock-num strong.low {
  color: var(--warn);
}
.stock-num span {
  font-size: 13px;
  color: var(--muted);
}

.tabs {
  display: flex;
  gap: 4px;
  padding: 4px;
  margin-bottom: 12px;
  border-radius: var(--radius);
  background: var(--surface-2);
}
.tabs button {
  flex: 1;
  min-height: 36px;
  border-radius: 9px;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
}
.tabs button.active {
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.08);
}

.panel {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.kv {
  margin: 0;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  overflow: hidden;
}
.kv > div {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 14px;
  border-bottom: 1px solid var(--border);
}
.kv > div:last-child {
  border-bottom: none;
}
.kv dt {
  font-size: 13px;
  color: var(--muted);
  flex: 0 0 auto;
}
.kv dd {
  margin: 0;
  font-size: 14px;
  text-align: right;
  word-break: break-word;
}

.batch {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
}
.batch.expired {
  border-color: color-mix(in srgb, var(--danger) 40%, var(--border));
}
.batch-main {
  flex: 1;
  min-width: 0;
}
.batch-line {
  display: flex;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
}
.batch-no {
  font-size: 14px;
  font-weight: 600;
}
.batch-meta {
  display: flex;
  gap: 10px;
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted);
}
.batch-qty {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
}
.batch-qty strong {
  font-size: 16px;
  font-variant-numeric: tabular-nums;
}
.batch-qty span {
  font-size: 11px;
  color: var(--muted);
}

.mv {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 11px 14px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
}
.mv-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.mv-type {
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: var(--surface-2);
  color: var(--muted);
  flex: 0 0 auto;
}
.mv-type--in {
  background: color-mix(in srgb, var(--ok) 16%, transparent);
  color: var(--ok);
}
.mv-type--out {
  background: color-mix(in srgb, var(--danger) 12%, transparent);
  color: var(--danger);
}
.mv-reason {
  font-size: 13px;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.mv-right {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex: 0 0 auto;
}
.mv-right strong {
  font-variant-numeric: tabular-nums;
}
.mv-right .up {
  color: var(--ok);
}
.mv-right .down {
  color: var(--danger);
}
.mv-after,
.mv-time {
  font-size: 11px;
  color: var(--muted);
}

.mode {
  display: flex;
  gap: 4px;
  padding: 4px;
  margin-bottom: 14px;
  border-radius: var(--radius);
  background: var(--surface-2);
}
.mode button {
  flex: 1;
  min-height: 34px;
  border-radius: 9px;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
}
.mode button.active {
  background: var(--surface);
  color: var(--text);
}
.convert {
  margin: 0 0 14px;
  padding: 10px 12px;
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--ok) 12%, transparent);
  color: var(--ok);
  font-size: 13px;
}
.err {
  margin: 0 0 8px;
  color: var(--danger);
  font-size: 13px;
}
.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.empty {
  margin: 32px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}

.row-ops {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 0 0 auto;
}
.row-ops button {
  min-height: 28px;
  padding: 0 9px;
  border-radius: 7px;
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.row-ops button.danger {
  color: var(--danger);
}
.mv-del {
  min-height: 24px;
  padding: 0 8px;
  border-radius: 6px;
  background: transparent;
  color: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.mv-del:hover {
  color: var(--danger);
  background: color-mix(in srgb, var(--danger) 10%, transparent);
}
.confirm-text {
  margin: 0;
  font-size: 14px;
  line-height: 1.7;
}
</style>
