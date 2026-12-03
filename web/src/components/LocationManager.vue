<template>
  <div class="lm">
    <p v-if="loading" class="hint">加载中…</p>
    <p v-else-if="items.length === 0" class="hint">还没有地点。加一个常用的，计划里就能选。</p>

    <div v-for="l in items" :key="l.id" class="row">
      <div class="main">
        <div class="name">{{ l.name }}</div>
        <div class="meta">
          <span class="tag">{{ kindLabel(l.kind) }}</span>
          <span v-if="l.address">{{ l.address }}</span>
        </div>
      </div>
      <div class="ops">
        <button type="button" @click="openEdit(l)">编辑</button>
        <button type="button" class="danger" @click="archive(l)">归档</button>
      </div>
    </div>

    <AppButton size="sm" variant="soft" icon="plus" @click="openCreate">新增地点</AppButton>

    <AppModal v-model="formOpen" :title="editing ? '编辑地点' : '新增地点'">
      <AppInput v-model="form.name" label="名称" required placeholder="例如：社区医院" />
      <AppSelect v-model="form.kind" label="类型" :options="kinds" />
      <AppInput v-model="form.address" label="地址" placeholder="选填" />
      <p v-if="error" class="err">{{ error }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="formOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="saving" @click="save">保存</AppButton>
      </template>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import AppButton from './AppButton.vue'
import AppInput from './AppInput.vue'
import AppModal from './AppModal.vue'
import AppSelect from './AppSelect.vue'
import { locationApi } from '../api/medcare'
import type { Location } from '../api/types'
import { ui } from '../stores/ui'

const items = ref<Location[]>([])
const loading = ref(false)
const formOpen = ref(false)
const saving = ref(false)
const error = ref('')
const editing = ref<Location | null>(null)

const form = reactive({ name: '', kind: 'home', address: '' })

const kinds = [
  { value: 'home', label: '居家' },
  { value: 'clinic', label: '诊所' },
  { value: 'hospital', label: '医院' },
  { value: 'pharmacy', label: '药房' },
  { value: 'other', label: '其他' },
]

function kindLabel(k: string) {
  return kinds.find((x) => x.value === k)?.label ?? k
}

async function load() {
  loading.value = true
  try {
    const res = await locationApi.list()
    items.value = res.items
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载地点失败', 'error')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  form.name = ''
  form.kind = 'home'
  form.address = ''
  error.value = ''
  formOpen.value = true
}

function openEdit(l: Location) {
  editing.value = l
  form.name = l.name
  form.kind = l.kind
  form.address = l.address
  error.value = ''
  formOpen.value = true
}

async function save() {
  error.value = ''
  if (!form.name.trim()) {
    error.value = '名称不能为空'
    return
  }
  saving.value = true
  try {
    const payload = { name: form.name.trim(), kind: form.kind, address: form.address.trim() }
    if (editing.value) {
      await locationApi.update(editing.value.id, payload)
      ui.toast('已保存', 'ok')
    } else {
      await locationApi.create(payload)
      ui.toast('地点已添加', 'ok')
    }
    formOpen.value = false
    await load()
  } catch (e) {
    error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

async function archive(l: Location) {
  try {
    await locationApi.archive(l.id)
    ui.toast('已归档', 'ok')
    await load()
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '归档失败', 'error')
  }
}

onMounted(load)
</script>

<style scoped>
.lm {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
}
.hint {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.6;
}
.row {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 10px 12px;
  border-radius: var(--radius);
  background: var(--surface-2);
}
.main {
  flex: 1;
  min-width: 0;
}
.name {
  font-size: 14px;
  font-weight: 600;
}
.meta {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-top: 3px;
  font-size: 12px;
  color: var(--muted);
}
.tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface);
  font-size: 11px;
  font-weight: 600;
  flex: 0 0 auto;
}
.ops {
  display: flex;
  gap: 5px;
  flex: 0 0 auto;
}
.ops button {
  min-height: 28px;
  padding: 0 9px;
  border-radius: 7px;
  background: var(--surface);
  color: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.ops button.danger {
  color: var(--danger);
}
.err {
  margin: 0 0 8px;
  color: var(--danger);
  font-size: 13px;
}
</style>
