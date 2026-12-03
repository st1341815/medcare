<template>
  <label class="field">
    <span v-if="label" class="field__label">
      {{ label }}
      <em v-if="required" class="req">*</em>
    </span>
    <input
      :type="type"
      :value="modelValue"
      :placeholder="placeholder"
      :inputmode="inputmode"
      :step="step"
      :min="min"
      :disabled="disabled"
      class="field__input"
      @input="onInput"
    />
    <span v-if="hint" class="field__hint">{{ hint }}</span>
  </label>
</template>

<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    modelValue: string | number
    label?: string
    type?: 'text' | 'number' | 'password' | 'date'
    placeholder?: string
    hint?: string
    inputmode?: 'text' | 'decimal' | 'numeric'
    step?: string | number
    min?: string | number
    disabled?: boolean
    required?: boolean
  }>(),
  {
    label: '',
    type: 'text',
    placeholder: '',
    hint: '',
    inputmode: 'text',
    step: undefined,
    min: undefined,
    disabled: false,
    required: false,
  },
)

const emit = defineEmits<{ 'update:modelValue': [string | number] }>()

function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  if (props.type === 'number') {
    // 空串保留空串，让用户能删干净；有值才转数字
    emit('update:modelValue', el.value === '' ? '' : Number(el.value))
    return
  }
  emit('update:modelValue', el.value)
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
.req {
  color: var(--danger);
  font-style: normal;
  margin-left: 2px;
}
.field__input {
  width: 100%;
  min-height: var(--tap);
  padding: 0 14px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  outline: none;
  transition: border-color 0.15s ease;
}
.field__input:focus {
  border-color: var(--primary);
}
.field__input:disabled {
  opacity: 0.6;
}
.field__hint {
  display: block;
  margin-top: 5px;
  font-size: 12px;
  color: var(--muted);
}
</style>
