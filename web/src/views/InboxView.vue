<template>
  <div class="page">
    <header class="head">
      <div>
        <h1>消息</h1>
        <p class="sub">{{ unread }} 条未读</p>
      </div>
      <AppButton
        v-if="unread > 0"
        size="sm"
        variant="ghost"
        :loading="marking"
        @click="readAll"
      >
        全部已读
      </AppButton>
    </header>

    <p v-if="loading" class="empty">加载中…</p>
    <p v-else-if="items.length === 0" class="empty">还没有消息</p>

    <div v-else class="list">
      <button
        v-for="m in items"
        :key="m.id"
        type="button"
        class="msg"
        :class="{ unread: !m.read }"
        @click="read(m)"
      >
        <span class="dot" :class="{ on: !m.read }" />
        <div class="body">
          <div class="title-line">
            <span class="title">{{ m.title }}</span>
            <span class="time">{{ shortTime(m.created_at) }}</span>
          </div>
          <p class="text">{{ m.body }}</p>
        </div>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AppButton from '../components/AppButton.vue'
import { inboxApi } from '../api/medcare'
import type { InboxMessage } from '../api/types'
import { ui } from '../stores/ui'

const items = ref<InboxMessage[]>([])
const unread = ref(0)
const loading = ref(false)
const marking = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await inboxApi.list(false, 50)
    items.value = res.items
    unread.value = res.unread
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '加载失败', 'error')
  } finally {
    loading.value = false
  }
}

async function read(m: InboxMessage) {
  if (m.read) return
  try {
    await inboxApi.read(m.id)
    m.read = true
    unread.value = Math.max(0, unread.value - 1)
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '操作失败', 'error')
  }
}

async function readAll() {
  marking.value = true
  try {
    await inboxApi.readAll()
    items.value = items.value.map((m) => ({ ...m, read: true }))
    unread.value = 0
    ui.toast('已全部标记为已读', 'ok')
  } catch (e) {
    ui.toast(e instanceof Error ? e.message : '操作失败', 'error')
  } finally {
    marking.value = false
  }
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
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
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
.list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.msg {
  display: flex;
  gap: 10px;
  width: 100%;
  padding: 13px 14px;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--border);
  text-align: left;
}
.msg.unread {
  border-color: color-mix(in srgb, var(--primary) 35%, var(--border));
}
.dot {
  flex: 0 0 auto;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  margin-top: 7px;
  background: transparent;
}
.dot.on {
  background: var(--primary);
}
.body {
  flex: 1;
  min-width: 0;
}
.title-line {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}
.title {
  font-size: 14px;
  font-weight: 600;
}
.time {
  flex: 0 0 auto;
  font-size: 11px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.text {
  margin: 5px 0 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--muted);
  white-space: pre-wrap;
  word-break: break-word;
}
.empty {
  margin: 40px 0;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}
</style>
