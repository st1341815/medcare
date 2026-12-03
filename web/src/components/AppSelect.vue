<template>
  <div class="field">
    <span v-if="label" class="field__label">{{ label }}</span>
    <button type="button" class="trigger" :disabled="disabled" @click="open = true">
      <span :class="{ placeholder: !selectedLabel }">{{ selectedLabel || placeholder }}</span>
      <AppIcon name="more" :size="16" />
    </button>

    <AppModal v-model="open" :title="label || '请选择'">
      <div class="options">
        <button
          v-for="o in options"
          :key="String(o.value)"
          type="button"
          :class="{ active: o.value === modelValue }"
          @click="choose(o.value)"
        >
          <span>{{ o.label }}</span>
          <AppIcon v-if="o.value === modelValue" name="check" :size="16" />
        </button>
      </div>
    </AppModal>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import AppIcon from './AppIcon.vue'
import AppModal from './AppModal.vue'

export interface SelectOption {
  value: string | number
  label: string
}

const props = withDefaults(
  defineProps<{
    modelValue: string | number
    options: SelectOption[]
    label?: string
    placeholder?: string
    disabled?: boolean
  }>(),
  { label: '', placeholder: '请选择', disabled: false },
)

const emit = defineEmits<{ 'update:modelValue': [string | number] }>()

const open = ref(false)
const selectedLabel = computed(() => {
  const hit = props.options.find((o) => o.value === props.modelValue)
  if (hit) return hit.label
  // 候选里没有但值非空（历史数据里的自定义单位）：原样显示，不能变成空白
  return props.modelValue ? String(props.modelValue) : ''
})

function choose(v: string | number) {
  emit('update:modelValue', v)
  open.value = false
}
</script>

<style scoped>
.field {
  display: block;
  margin-bottom: 14px;
}
.field__label {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 6px;
}
.trigger {
  width: 100%;
  min-height: var(--tap);
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  text-align: left;
}
.trigger:disabled {
  opacity: 0.6;
}
.placeholder {
  color: var(--muted);
}
.options {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 55vh;
  overflow-y: auto;
}
.options button {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: var(--tap);
  padding: 0 14px;
  border-radius: var(--radius);
  background: var(--surface-2);
  font-size: 15px;
  text-align: left;
}
.options button.active {
  background: var(--primary-soft);
  color: var(--primary);
  font-weight: 600;
}
</style>
