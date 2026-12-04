<template>
  <div class="page">
    <div class="head">
      <h1>操作日志</h1>
      <AppButton size="sm" variant="ghost" :loading="loading" @click="reload">刷新</AppButton>
    </div>

    <!-- 筛选 -->
    <AppCard flat>
      <div class="filters">
        <AppSelect v-model="filter.entity" :options="entityOptions" label="类型" placeholder="全部类型" />
        <AppSelect v-model="filter.action" :options="actionOptions" label="动作" placeholder="全部动作" />
        <AppSelect v-model="filter.range" :options="rangeOptions" label="时间" />
      </div>
      <div class="search">
        <input
          v-model="filter.keyword"
          class="search__input"
          type="search"
          placeholder="搜索详情内容，回车查询"
          @keyup.enter="reload"
        />
        <AppButton size="sm" variant="soft" @click="reload">查询</AppButton>
      </div>
    </AppCard>

    <p class="summary">
      共 <b>{{ total }}</b> 条<template v-if="pages > 1"> · 第 {{ page }} / {{ pages }} 页</template>
    </p>

    <p v-if="loading && items.length === 0" class="hint">加载中…</p>
    <p v-else-if="items.length === 0" class="hint">没有符合条件的记录</p>

    <div v-for="l in items" :key="l.id" class="logrow">
      <span class="tag" :class="tagClass(l.action)">{{ l.action_label }}</span>
      <div class="logrow__main">
        <div class="logrow__title">
          <span class="entity">{{ l.entity_label }}</span>
          <template v-if="l.summary">
            <span class="sep">·</span>
            <span class="summary-text">{{ l.summary }}</span>
          </template>
        </div>
        <div class="logrow__meta">
          {{ fmtTime(l.created_at) }}
          <span v-if="l.detail && l.detail !== '{}'" class="detail" :title="l.detail">
            · {{ l.detail }}
          </span>
        </div>
      </div>
    </div>

    <!-- 分页 -->
    <div v-if="pages > 1" class="pager">
      <AppButton size="sm" variant="ghost" :disabled="page <= 1" @click="go(page - 1)">上一页</AppButton>
      <span class="pager__info">{{ page }} / {{ pages }}</span>
      <AppButton size="sm" variant="ghost" :disabled="page >= pages" @click="go(page + 1)">下一页</AppButton>
    </div>

    <!-- 清空 -->
    <div class="danger-zone">
      <AppButton size="sm" variant="ghost" @click="clearOpen = true">清空日志</AppButton>
      <p class="hint" style="margin: 6px 0 0">
        清空只删除这份操作记录，不影响药品、计划与用药数据。
      </p>
    </div>

    <AppModal v-model="clearOpen" title="清空日志">
      <p class="hint" style="margin-top: 0">
        删除后无法恢复。请输入「{{ clearText }}」以确认。
      </p>
      <AppInput v-model="clearConfirm" label="确认文字" :placeholder="clearText" />
      <template #footer>
        <AppButton variant="ghost" @click="clearOpen = false">取消</AppButton>
        <AppButton variant="primary" :loading="clearing" @click="doClear">清空</AppButton>
      </template>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import AppButton from '../components/AppButton.vue'
import AppCard from '../components/AppCard.vue'
import AppInput from '../components/AppInput.vue'
import AppModal from '../components/AppModal.vue'
import AppSelect from '../components/AppSelect.vue'
import { logApi } from '../api/medcare'
import type { OpLogItem } from '../api/types'
import { ui } from '../stores/ui'

const PAGE_SIZE = 50
const clearText = '清空日志'

const loading = ref(false)
const clearing = ref(false)
const items = ref<OpLogItem[]>([])
const total = ref(0)
const page = ref(1)

const filter = reactive({
  entity: '',
  action: '',
  range: '30',
  keyword: '',
})

const entityOptions = ref<{ value: string; label: string }[]>([{ value: '', label: '全部类型' }])
const actionOptions = ref<{ value: string; label: string }[]>([{ value: '', label: '全部动作' }])

const rangeOptions = [
  { value: 'today', label: '今天' },
  { value: '7', label: '近 7 天' },
  { value: '30', label: '近 30 天' },
  { value: '90', label: '近 90 天' },
  { value: 'all', label: '全部时间' },
]

const pages = computed(() => Math.max(1, Math.ceil(total.value / PAGE_SIZE)))

// 把「近 N 天」换算成 UTC 的 RFC3339，与后端 created_at 的存储格式一致
function rangeFrom(v: string): string {
  if (v === 'all') return ''
  const d = new Date()
  d.setHours(0, 0, 0, 0)
  if (v !== 'today') {
    d.setDate(d.getDate() - (Number(v) - 1))
  }
  return d.toISOString()
}

async function loadFacets() {
  try {
    const f = await logApi.facets()
    entityOptions.value = [{ value: '', label: '全部类型' }].concat(
      f.entities.map((e) => ({ value: e.value, label: `${e.label}（${e.count}）` })),
    )
    actionOptions.value = [{ value: '', label: '全部动作' }].concat(
      f.actions.map((a) => ({ value: a.value, label: a.label })),
    )
  } catch {
    // 下拉候选拉不到不影响主列表
  }
}

async function load() {
  loading.value = true
  try {
    const res = await logApi.list({
      entity: filter.entity,
      action: filter.action,
      from: rangeFrom(filter.range),
      keyword: filter.keyword.trim(),
      limit: PAGE_SIZE,
      offset: (page.value - 1) * PAGE_SIZE,
    })
    items.value = res.items
    total.value = res.total
    // 翻到超出范围的页时回退（例如清空后）
    if (items.value.length === 0 && page.value > 1) {
      page.value = 1
      await load()
    }
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载日志失败', 'error')
  } finally {
    loading.value = false
  }
}

function reload() {
  page.value = 1
  load()
}

function go(p: number) {
  if (p < 1 || p > pages.value) return
  page.value = p
  load()
}

async function doClear() {
  if (clearConfirm.value.trim() !== clearText) {
    ui.toast(`请输入「${clearText}」以确认`, 'error')
    return
  }
  clearing.value = true
  try {
    const r = await logApi.clear(clearConfirm.value.trim())
    ui.toast(r.message, 'ok')
    clearOpen.value = false
    clearConfirm.value = ''
    page.value = 1
    await Promise.all([load(), loadFacets()])
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '清空失败', 'error')
  } finally {
    clearing.value = false
  }
}

// 切换筛选后自动刷新（关键词除外，避免每敲一个字就查一次）
watch(
  () => [filter.entity, filter.action, filter.range],
  () => reload(),
)

function tagClass(action: string) {
  if (action.startsWith('stock') || action === 'complete' || action === 'create') return 'tag--ok'
  if (action === 'undo' || action === 'skip' || action === 'snooze') return 'tag--warn'
  if (action === 'delete' || action === 'void' || action === 'reset' || action === 'revoke') {
    return 'tag--danger'
  }
  return 'tag--plain'
}

function fmtTime(iso: string) {
  if (!iso) return ''
  return new Date(iso).toLocaleString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

const clearOpen = ref(false)
const clearConfirm = ref('')

onMounted(async () => {
  await Promise.all([loadFacets(), load()])
})
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.head h1 {
  margin: 0;
}
.filters {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
}
.search {
  display: flex;
  gap: 8px;
  margin-top: 10px;
}
.search__input {
  flex: 1;
  min-width: 0;
  padding: 9px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  color: inherit;
  font-size: 13px;
}
.search__input:focus {
  outline: 2px solid var(--accent-soft);
  outline-offset: 1px;
}
.summary {
  font-size: 12px;
  color: var(--muted);
  margin: 14px 0 8px;
}
.logrow {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 4px;
  border-bottom: 1px solid var(--border);
}
.logrow:last-of-type {
  border-bottom: none;
}
.tag {
  flex: none;
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border);
  white-space: nowrap;
  margin-top: 2px;
}
.tag--ok {
  color: var(--ok, #1f7a4d);
  border-color: currentColor;
}
.tag--warn {
  color: var(--warn, #b7791f);
  border-color: currentColor;
}
.tag--danger {
  color: var(--danger);
  border-color: currentColor;
}
.tag--plain {
  color: var(--muted);
}
.logrow__main {
  flex: 1;
  min-width: 0;
}
.logrow__title {
  font-size: 13px;
  line-height: 1.45;
  word-break: break-word;
}
.entity {
  font-weight: 600;
}
.sep {
  color: var(--muted);
  margin: 0 4px;
}
.summary-text {
  color: var(--text);
}
.logrow__meta {
  font-size: 11px;
  color: var(--muted);
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.detail {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.pager {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  margin: 16px 0;
}
.pager__info {
  font-size: 12px;
  color: var(--muted);
}
.danger-zone {
  margin-top: 24px;
  padding-top: 16px;
  border-top: 1px dashed var(--border);
}
</style>
