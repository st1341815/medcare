<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="modelValue" class="overlay" @click.self="close">
        <Transition name="sheet" appear>
          <div
            v-if="modelValue"
            class="panel"
            role="dialog"
            aria-modal="true"
            :aria-label="title"
            :class="{ 'panel--wide': wide }"
          >
            <header class="panel__head">
              <h3 class="panel__title">{{ title }}</h3>
              <button class="panel__close" type="button" aria-label="关闭" @click="close">
                <AppIcon name="close" :size="18" />
              </button>
            </header>
            <div class="panel__body"><slot /></div>
            <footer v-if="$slots.footer" class="panel__foot">
              <slot name="footer" />
            </footer>
          </div>
        </Transition>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount, watch } from 'vue'
import AppIcon from './AppIcon.vue'

const props = withDefaults(
  defineProps<{ modelValue: boolean; title?: string; wide?: boolean; closeOnBackdrop?: boolean }>(),
  { title: '', wide: false, closeOnBackdrop: true },
)

const emit = defineEmits<{ 'update:modelValue': [boolean] }>()

function close() {
  emit('update:modelValue', false)
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') close()
}

// 打开时锁 body 滚动 + 监听 ESC；关闭时还原
watch(
  () => props.modelValue,
  (open) => {
    document.body.style.overflow = open ? 'hidden' : ''
    if (open) {
      window.addEventListener('keydown', onKey)
    } else {
      window.removeEventListener('keydown', onKey)
    }
  },
)

onBeforeUnmount(() => {
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onKey)
})
</script>

<style scoped>
.overlay {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(0, 0, 0, 0.42);
  display: flex;
  align-items: flex-end;
  justify-content: center;
}
@media (min-width: 640px) {
  .overlay {
    align-items: center;
    padding: 24px;
  }
}

.panel {
  width: 100%;
  max-height: 88vh;
  display: flex;
  flex-direction: column;
  background: var(--surface);
  color: var(--text);
  border-radius: 20px 20px 0 0;
  padding-bottom: env(safe-area-inset-bottom);
  box-shadow: 0 -8px 40px rgba(0, 0, 0, 0.18);
}
@media (min-width: 640px) {
  .panel {
    max-width: 420px;
    border-radius: var(--radius-lg);
    padding-bottom: 0;
  }
  .panel--wide {
    max-width: 560px;
  }
}

.panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 18px 8px;
}
.panel__title {
  margin: 0;
  font-size: 16px;
  font-weight: 700;
}
.panel__close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  color: var(--muted);
  background: var(--surface-2);
}
.panel__body {
  padding: 4px 18px 18px;
  overflow-y: auto;
}
.panel__foot {
  display: flex;
  gap: 10px;
  padding: 12px 18px 18px;
  border-top: 1px solid var(--border);
}
.panel__foot > :deep(*) {
  flex: 1;
}
</style>
