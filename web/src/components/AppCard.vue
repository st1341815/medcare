<template>
  <section class="card" :class="{ 'card--flat': flat }">
    <header v-if="title || $slots.header" class="card__head">
      <slot name="header">
        <h2 class="card__title">{{ title }}</h2>
      </slot>
      <div v-if="$slots.action" class="card__action"><slot name="action" /></div>
    </header>
    <div class="card__body"><slot /></div>
  </section>
</template>

<script setup lang="ts">
withDefaults(defineProps<{ title?: string; flat?: boolean }>(), { title: '', flat: false })
</script>

<style scoped>
.card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow);
  overflow: hidden;
}
.card--flat {
  box-shadow: none;
}
.card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px 0;
}
.card__title {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
}
.card__action {
  display: flex;
  align-items: center;
  gap: 8px;
}
.card__body {
  padding: 12px 16px 16px;
}
</style>
