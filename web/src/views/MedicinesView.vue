<template>
  <div class="page">
    <header class="head">
      <div class="search">
        <input v-model="keyword" type="search" placeholder="搜索药品名或规格" @input="onInput" />
      </div>
      <AppButton icon="plus" variant="primary" size="sm" @click="openCreate">新增</AppButton>
    </header>

    <div class="chips">
      <button
        v-for="c in filters"
        :key="c.key"
        type="button"
        :class="{ active: filter === c.key }"
        @click="setFilter(c.key)"
      >
        {{ c.label }}
        <span v-if="c.key === 'all' && total > 0" class="count">{{ total }}</span>
      </button>
    </div>

    <p v-if="loading" class="empty-state">加载中…</p>
    <p v-else-if="items.length === 0" class="empty-state">
      {{ filter === 'archived' ? '没有已归档的药品' : '还没有药品，先新增一个' }}
    </p>

    <div v-else class="list">
      <button v-for="m in items" :key="m.id" type="button" class="row" @click="goDetail(m.id)">
        <div class="thumb" :class="{ 'thumb--empty': !m.has_image }">
          <img v-if="m.has_image" :src="medicineImageUrl(m.id, m.updated_at)" alt="" loading="lazy" />
          <span v-else>{{ m.name.slice(0, 1) }}</span>
        </div>
        <div class="row-main">
          <div class="name-line">
            <span class="name">{{ m.name }}</span>
            <span v-if="m.category" class="tag">{{ m.category }}</span>
            <span v-if="m.low_stock" class="tag tag--warn">库存低</span>
            <span v-if="m.archived" class="tag">已归档</span>
          </div>
          <div class="meta">
            <span v-if="m.spec">{{ m.spec }}</span>
            <span v-if="m.form">{{ m.form }}</span>
            <span v-if="m.route">{{ m.route }}</span>
          </div>
        </div>
        <div class="stock">
          <strong :class="{ low: m.low_stock }">{{ fmtQty(m.stock_quantity) }}</strong>
          <span>{{ m.unit || '单位' }}</span>
        </div>
      </button>
    </div>

    <MedicineForm v-model="formOpen" :medicine="null" @saved="load" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import MedicineForm from '../components/MedicineForm.vue'
import { medicineApi, medicineImageUrl } from '../api/medcare'
import type { Medicine } from '../api/types'
import { ui } from '../stores/ui'

const router = useRouter()
const items = ref<Medicine[]>([])
const total = ref(0)
const loading = ref(false)
const keyword = ref('')
const filter = ref<'all' | 'low' | 'archived'>('all')
const formOpen = ref(false)

const filters = [
  { key: 'all' as const, label: '全部' },
  { key: 'low' as const, label: '低库存' },
  { key: 'archived' as const, label: '已归档' },
]

let timer: number | undefined
function onInput() {
  window.clearTimeout(timer)
  timer = window.setTimeout(load, 300)
}

function setFilter(k: 'all' | 'low' | 'archived') {
  filter.value = k
  load()
}

async function load() {
  loading.value = true
  try {
    const res = await medicineApi.list({
      keyword: keyword.value.trim() || undefined,
      low_stock: filter.value === 'low',
      include_archived: filter.value === 'archived',
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  formOpen.value = true
}

function goDetail(id: number) {
  router.push({ name: 'medicine-detail', params: { id } })
}

function fmtQty(v: number) {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, '')
}

onMounted(load)
</script>

<style scoped>
.head {
  display: flex;
  gap: 10px;
  margin-bottom: 12px;
}
.search {
  flex: 1;
}
.search input {
  width: 100%;
  min-height: var(--tap);
  padding: 0 14px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--text);
  outline: none;
}
.search input:focus {
  border-color: var(--primary);
}

.chips {
  display: flex;
  gap: 8px;
  margin-bottom: 14px;
  overflow-x: auto;
}
.chips button {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 34px;
  padding: 0 14px;
  border-radius: 999px;
  background: var(--surface);
  border: 1px solid var(--border);
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
}
.chips button.active {
  background: var(--primary-soft);
  border-color: transparent;
  color: var(--primary);
}
.count {
  font-size: 11px;
  opacity: 0.7;
}

.empty-state {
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
}
.thumb {
  flex: 0 0 auto;
  width: 44px;
  height: 44px;
  border-radius: 10px;
  overflow: hidden;
  background: var(--surface-2);
  display: grid;
  place-items: center;
}
.thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.thumb span {
  font-size: 16px;
  font-weight: 700;
  color: var(--muted);
}
.row-main {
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
}
.tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.tag--warn {
  background: color-mix(in srgb, var(--warn) 16%, transparent);
  color: var(--warn);
}
.meta {
  display: flex;
  gap: 10px;
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted);
}
.stock {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  flex: 0 0 auto;
}
.stock strong {
  font-size: 16px;
  font-variant-numeric: tabular-nums;
}
.stock strong.low {
  color: var(--warn);
}
.stock span {
  font-size: 11px;
  color: var(--muted);
}
</style>
