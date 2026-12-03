<template>
  <Teleport to="body">
    <div class="stack" aria-live="polite">
      <TransitionGroup name="fade">
        <div v-for="t in ui.toasts" :key="t.id" class="toast" :class="`toast--${t.kind}`">
          <span class="dot" />
          <span class="text">{{ t.text }}</span>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { ui } from '../stores/ui'
</script>

<style scoped>
.stack {
  position: fixed;
  z-index: 80;
  top: calc(12px + env(safe-area-inset-top));
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: min(92vw, 420px);
  pointer-events: none;
}
.toast {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 14px;
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--border);
  box-shadow: var(--shadow);
  font-size: 14px;
  line-height: 1.45;
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  margin-top: 6px;
  flex: 0 0 auto;
  background: var(--muted);
}
.toast--ok .dot {
  background: var(--ok);
}
.toast--error .dot {
  background: var(--danger);
}
.toast--info .dot {
  background: var(--primary);
}
.text {
  flex: 1;
}
</style>
