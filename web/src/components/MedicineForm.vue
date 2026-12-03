<template>
  <AppModal v-model="open" :title="isEdit ? '编辑药品' : '新增药品'" wide>
    <!-- 药品图片 -->
    <div class="image-field">
      <span class="image-label">药品图片</span>
      <div class="image-row">
        <button type="button" class="image-box" @click="pickFile">
          <img v-if="preview" :src="preview" alt="药品图片" />
          <span v-else class="image-placeholder">+ 上传图片</span>
        </button>
        <div class="image-hint">
          <p v-if="ocrLoading" class="ocr-state">正在识别包装上的文字…</p>
          <p v-else-if="ocrHint" class="ocr-state" :class="{ warn: ocrFailed }">{{ ocrHint }}</p>
          <p v-else>拍药盒正面即可，能看清名称和规格；上传后会自动识别并填表。</p>
          <p class="muted">支持 JPG / PNG / WebP，单张不超过 8MB。</p>
          <button v-if="preview" type="button" class="remove" @click="clearImage">删除图片</button>
        </div>
      </div>
      <input ref="fileRef" type="file" accept="image/jpeg,image/png,image/webp" hidden @change="onPickFile" />
    </div>

    <AppInput v-model="form.name" label="药品名称" required placeholder="例如：二甲双胍缓释片" />
    <AppInput v-model="form.generic_name" label="通用名" placeholder="选填，例如：盐酸二甲双胍" />
    <div class="grid2">
      <AppInput v-model="form.spec" label="规格" placeholder="0.5g×24片" />
      <AppInput v-model="form.manufacturer" label="制药厂" placeholder="选填，例如：中美上海施贵宝" />
    </div>
    <div class="grid2">
      <AppSelect v-model="form.unit" label="计量单位" :options="UNIT_OPTIONS" />
      <AppInput v-model="form.category" label="分类" placeholder="降糖 / 调脂…" />
    </div>
    <div class="grid2">
      <AppSelect v-model="form.form" label="剂型" :options="formOptions" />
      <AppSelect v-model="form.route" label="给药途径" :options="routeOptions" />
    </div>
    <div class="grid2">
      <AppInput
        v-model="form.per_pack_qty"
        label="每包装含量"
        type="number"
        inputmode="decimal"
        hint="一盒多少片，入库时按盒换算用"
      />
      <AppInput
        v-model="form.low_stock_threshold"
        label="低库存阈值"
        type="number"
        inputmode="decimal"
        hint="库存低于此值提醒"
      />
    </div>
    <AppInput
      v-model="form.expiry_warn_days"
      label="临期预警天数"
      type="number"
      inputmode="numeric"
      hint="到期前多少天提醒"
    />
    <AppInput v-model="form.note" label="备注" placeholder="选填" />

    <p v-if="error" class="err">{{ error }}</p>

    <template #footer>
      <AppButton variant="ghost" @click="open = false">取消</AppButton>
      <AppButton variant="primary" :loading="saving" @click="save">保存</AppButton>
    </template>
  </AppModal>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import AppButton from './AppButton.vue'
import AppInput from './AppInput.vue'
import AppModal from './AppModal.vue'
import AppSelect from './AppSelect.vue'
import { DEFAULT_UNIT, UNIT_OPTIONS } from '../constants/units'
import { medicineApi, medicineImageUrl } from '../api/medcare'
import type { Medicine } from '../api/types'
import { ui } from '../stores/ui'

const props = defineProps<{ modelValue: boolean; medicine?: Medicine | null }>()
const emit = defineEmits<{ 'update:modelValue': [boolean]; saved: [] }>()

const open = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})

const isEdit = computed(() => !!props.medicine?.id)

const formOptions = [
  { value: '片剂', label: '片剂' },
  { value: '胶囊', label: '胶囊' },
  { value: '颗粒', label: '颗粒' },
  { value: '口服液', label: '口服液' },
  { value: '滴剂', label: '滴剂' },
  { value: '注射液', label: '注射液' },
  { value: '软膏', label: '软膏' },
  { value: '其他', label: '其他' },
]

const routeOptions = [
  { value: '口服', label: '口服' },
  { value: '外用', label: '外用' },
  { value: '注射', label: '注射' },
  { value: '输液', label: '输液' },
  { value: '舌下', label: '舌下' },
  { value: '吸入', label: '吸入' },
]

const blank = {
  name: '',
  generic_name: '',
  spec: '',
  form: '片剂',
  route: '口服',
  category: '',
  manufacturer: '',
  unit: DEFAULT_UNIT,
  per_pack_qty: '' as number | string,
  low_stock_threshold: '' as number | string,
  expiry_warn_days: '' as number | string,
  note: '',
}

const form = reactive({ ...blank })
const saving = ref(false)
const error = ref('')

// 图片：pendingFile 是新选的；removeExisting 表示用户要删掉已保存的那张
const fileRef = ref<HTMLInputElement | null>(null)
const pendingFile = ref<File | null>(null)
const pendingUrl = ref('')
const removeExisting = ref(false)
const ocrLoading = ref(false)
const ocrHint = ref('')
const ocrFailed = ref(false)

const preview = computed(() => {
  if (pendingUrl.value) return pendingUrl.value
  if (!removeExisting.value && props.medicine?.has_image) {
    return medicineImageUrl(props.medicine.id, props.medicine.updated_at)
  }
  return ''
})

watch(
  () => props.modelValue,
  (v) => {
    if (!v) return
    error.value = ''
    clearPendingImage()
    removeExisting.value = false
    const m = props.medicine
    if (m) {
      Object.assign(form, {
        name: m.name,
        generic_name: m.generic_name,
        spec: m.spec,
        form: m.form || '片剂',
        route: m.route || '口服',
        category: m.category,
        manufacturer: m.manufacturer ?? '',
        unit: m.unit,
        per_pack_qty: m.per_pack_qty || '',
        low_stock_threshold: m.low_stock_threshold || '',
        expiry_warn_days: m.expiry_warn_days || '',
        note: m.note,
      })
    } else {
      Object.assign(form, blank)
    }
  },
)

function clearPendingImage() {
  if (pendingUrl.value) URL.revokeObjectURL(pendingUrl.value)
  pendingUrl.value = ''
  pendingFile.value = null
  if (fileRef.value) fileRef.value.value = ''
}

function pickFile() {
  fileRef.value?.click()
}

async function onPickFile(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f) return
  if (f.size > 8 * 1024 * 1024) {
    error.value = '图片不能超过 8MB'
    input.value = ''
    return
  }
  clearPendingImage()
  pendingFile.value = f
  pendingUrl.value = URL.createObjectURL(f)
  removeExisting.value = false
  error.value = ''
  await runOCR(f)
}

/**
 * 上传后自动识别，只填空字段 —— 用户已经手填的内容不覆盖。
 * 识别结果一律当「建议」：还要用户在表单里核对后才保存。
 */
async function runOCR(f: File) {
  ocrLoading.value = true
  ocrFailed.value = false
  ocrHint.value = ''
  try {
    const res = await medicineApi.ocr(f)
    const ex = res.extracted
    let filled = 0
    if (ex.name && !form.name.trim()) {
      form.name = ex.name
      filled++
    }
    if (ex.spec && !form.spec.trim()) {
      form.spec = ex.spec
      filled++
    }
    if (ex.manufacturer && !form.manufacturer.trim()) {
      form.manufacturer = ex.manufacturer
      filled++
    }
    if (ex.per_pack_qty > 0 && !form.per_pack_qty) {
      form.per_pack_qty = ex.per_pack_qty
      filled++
    }
    if (ex.unit && !form.unit) {
      form.unit = ex.unit
      filled++
    }
    if (filled > 0) {
      ocrHint.value = `已识别并填入 ${filled} 项，请核对后保存`
    } else if (ex.raw.length > 0) {
      ocrHint.value = '识别到了文字，但没提取出可用字段，请手动填写'
      ocrFailed.value = true
    } else {
      ocrHint.value = '没识别到文字，换个光线更好的角度再试'
      ocrFailed.value = true
    }
  } catch (err) {
    ocrFailed.value = true
    const msg = err instanceof Error ? err.message : '识别失败'
    // 引擎没装时不要吓用户，OCR 本来就是增强功能
    ocrHint.value = msg.includes('OCR') ? `自动识别不可用：${msg}` : `自动识别失败：${msg}`
  } finally {
    ocrLoading.value = false
  }
}

function clearImage() {
  clearPendingImage()
  removeExisting.value = !!props.medicine?.has_image
}

function num(v: number | string) {
  return typeof v === 'number' ? v : Number(v) || 0
}

async function save() {
  error.value = ''
  if (!form.name.trim()) {
    error.value = '药品名称不能为空'
    return
  }
  saving.value = true
  try {
    const payload = {
      name: form.name.trim(),
      generic_name: form.generic_name.trim(),
      spec: form.spec.trim(),
      form: form.form,
      route: form.route,
      category: form.category.trim(),
      manufacturer: form.manufacturer.trim(),
      unit: form.unit.trim(),
      per_pack_qty: num(form.per_pack_qty),
      low_stock_threshold: num(form.low_stock_threshold),
      expiry_warn_days: num(form.expiry_warn_days),
      note: form.note.trim(),
    }
    let saved: Medicine
    if (props.medicine?.id) {
      saved = await medicineApi.update(props.medicine.id, payload)
    } else {
      saved = await medicineApi.create(payload)
    }

    // 图片要等药品有 ID 之后才能传
    if (pendingFile.value) {
      await medicineApi.uploadImage(saved.id, pendingFile.value)
    } else if (removeExisting.value) {
      await medicineApi.deleteImage(saved.id)
    }

    ui.toast(props.medicine?.id ? '已保存' : '药品已创建，记得入库', 'ok')
    clearPendingImage()
    open.value = false
    emit('saved')
  } catch (e) {
    error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.err {
  margin: 0 0 8px;
  color: var(--danger);
  font-size: 13px;
}

.image-field {
  margin-bottom: 16px;
}
.image-label {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 8px;
}
.image-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}
.image-box {
  flex: 0 0 88px;
  width: 88px;
  height: 88px;
  border-radius: var(--radius);
  border: 1px dashed var(--border);
  background: var(--surface-2);
  display: grid;
  place-items: center;
  overflow: hidden;
  padding: 0;
}
.image-box img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.image-placeholder {
  font-size: 12px;
  color: var(--muted);
}
.image-hint {
  flex: 1;
  min-width: 0;
}
.image-hint p {
  margin: 0 0 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted);
}
.image-hint .muted {
  opacity: 0.75;
}
.ocr-state {
  color: var(--primary) !important;
  font-weight: 600;
}
.ocr-state.warn {
  color: var(--warn) !important;
}
.remove {
  margin-top: 4px;
  min-height: 28px;
  padding: 0 10px;
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--danger);
  font-size: 12px;
  font-weight: 600;
}
</style>
