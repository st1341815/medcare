<template>
  <div class="shell">
    <!-- 顶部导航条：品牌 + 页签 + 右侧操作，版心与内容区共用 --page-w -->
    <header class="topbar">
      <div class="bar-inner">
        <div class="brand">
          <span class="dot" />
          <h1>用药管理</h1>
          <span class="ver">v{{ appVersion || '—' }}</span>
        </div>

        <nav class="tabs">
          <RouterLink v-for="item in nav" :key="item.name" :to="item.to" class="tab">
            <span>{{ item.label }}</span>
            <span v-if="item.badge && unread > 0" class="badge">{{ unread > 99 ? '99+' : unread }}</span>
          </RouterLink>
        </nav>

        <div class="tb-right">
          <button
            class="icon-round"
            type="button"
            :aria-label="themeLabel"
            :title="themeLabel"
            @click="cycleTheme"
          >
            <AppIcon :name="ui.theme === 'dark' ? 'sun' : 'moon'" :size="16" />
          </button>
          <button
            v-if="!auth.fnos"
            class="icon-round"
            type="button"
            aria-label="退出登录"
            title="退出登录"
            @click="onLogout"
          >
            <AppIcon name="close" :size="16" />
          </button>
        </div>
      </div>
    </header>

    <main class="wrap">
      <RouterView v-slot="{ Component }">
        <Transition name="page" mode="out-in">
          <component :is="Component" />
        </Transition>
      </RouterView>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppIcon from '../components/AppIcon.vue'
import { inboxApi } from '../api/medcare'
import { auth } from '../stores/auth'
import { ui } from '../stores/ui'
import { appVersion, loadVersion } from '../stores/version'

const route = useRoute()
const router = useRouter()

const nav = [
  { name: 'today', to: '/today', label: '今日', badge: false },
  { name: 'plans', to: '/plans', label: '计划', badge: false },
  { name: 'prescriptions', to: '/prescriptions', label: '处方', badge: false },
  { name: 'medicines', to: '/medicines', label: '药品', badge: false },
  { name: 'stats', to: '/stats', label: '统计', badge: false },
  { name: 'logs', to: '/logs', label: '日志', badge: false },
  { name: 'channels', to: '/channels', label: '通知', badge: false },
  { name: 'inbox', to: '/inbox', label: '消息', badge: true },
  { name: 'settings', to: '/settings', label: '设置', badge: false },
]

const unread = ref(0)

async function refreshUnread() {
  try {
    const res = await inboxApi.unreadCount()
    unread.value = res.unread
  } catch {
    /* 角标拿不到不影响主流程 */
  }
}

const themeLabel = computed(() => {
  if (ui.theme === 'light') return '亮色'
  if (ui.theme === 'dark') return '暗色'
  return '跟随系统'
})

function cycleTheme() {
  const next = ui.theme === 'auto' ? 'light' : ui.theme === 'light' ? 'dark' : 'auto'
  ui.setTheme(next)
  ui.toast(`主题：${next === 'auto' ? '跟随系统' : next === 'light' ? '亮色' : '暗色'}`, 'ok')
}

async function onLogout() {
  await auth.logout()
  router.replace({ name: 'login' })
}

onMounted(() => {
  loadVersion()
  refreshUnread()
})

watch(
  () => route.fullPath,
  () => refreshUnread(),
)
</script>

<style scoped>
.shell {
  min-height: 100%;
  background: var(--bg);
}

/* ── 顶部导航条 ── */
.topbar {
  position: sticky;
  top: 0;
  z-index: 30;
  background: color-mix(in srgb, var(--surface) 92%, transparent);
  backdrop-filter: saturate(160%) blur(12px);
  -webkit-backdrop-filter: saturate(160%) blur(12px);
  border-bottom: 1px solid var(--border);
}
.bar-inner {
  max-width: var(--page-w);
  margin: 0 auto;
  padding: 8px var(--page-pad);
  padding-top: calc(8px + env(safe-area-inset-top));
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}
.brand {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
  min-width: 0;
}
.dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  flex: 0 0 auto;
  background: var(--primary);
  box-shadow: 0 0 0 3px var(--primary-soft);
}
h1 {
  margin: 0;
  font-size: 15px;
  font-weight: 650;
  letter-spacing: 0.2px;
  white-space: nowrap;
}
.ver {
  font-size: 11.5px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  user-select: text;
}

/* 页签：胶囊底 + 选中项白底浮起（对齐 EasyNVR 的 tabs） */
.tabs {
  display: flex;
  gap: 2px;
  flex: 0 1 auto;
  min-width: 0;
  overflow-x: auto;
  background: var(--surface-2);
  border-radius: 999px;
  padding: 3px;
  scrollbar-width: none;
}
.tabs::-webkit-scrollbar {
  display: none;
}
.tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 6px 14px;
  border-radius: 999px;
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
  text-decoration: none;
  white-space: nowrap;
  transition: color 0.22s ease, background 0.22s ease;
}
.tab:hover {
  color: var(--text);
}
.tab.router-link-active {
  background: var(--surface);
  color: var(--text);
  box-shadow: var(--shadow);
}
.badge {
  min-width: 17px;
  height: 17px;
  padding: 0 5px;
  border-radius: 999px;
  background: var(--danger);
  color: #fff;
  font-size: 10px;
  font-weight: 700;
  display: grid;
  place-items: center;
}

.tb-right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
}
.icon-round {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--muted);
  display: grid;
  place-items: center;
  transition: background 0.2s ease, color 0.2s ease;
}
.icon-round:hover {
  background: var(--surface-2);
  color: var(--text);
}

/* ── 内容区：与顶栏同宽，铺满大屏 ── */
.wrap {
  max-width: var(--page-w);
  margin: 0 auto;
  padding: 18px var(--page-pad) 48px;
}
@media (max-width: 899px) {
  .bar-inner {
    gap: 10px;
  }
  .tabs {
    order: 3;
    width: 100%;
    margin-top: 2px;
  }
  .wrap {
    padding: 14px 16px 40px;
  }
}
</style>
