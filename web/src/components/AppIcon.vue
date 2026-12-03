<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    :stroke-width="stroke"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path v-for="(d, i) in paths" :key="i" :d="d" />
  </svg>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{ name: string; size?: number; stroke?: number }>(),
  { size: 20, stroke: 1.8 },
)

const icons: Record<string, string[]> = {
  home: ['M3 10.5 12 3l9 7.5', 'M5 9.5V21h14V9.5'],
  plan: ['M8 3v4M16 3v4', 'M4 7h16v14H4z', 'M8 12h8M8 16h5'],
  pill: ['M10.5 3.5a5 5 0 0 1 7 7l-7 7a5 5 0 0 1-7-7z', 'M7 7l10 10'],
  chart: ['M4 20V10M10 20V4M16 20v-7M22 20H2'],
  more: ['M4 7h16M4 12h16M4 17h16'],
  check: ['M4 12.5 9 17.5 20 6.5'],
  clock: ['M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z', 'M12 7v5l3 2'],
  undo: ['M4 10h9a5 5 0 0 1 0 10H8', 'M8 6 4 10l4 4'],
  alert: ['M12 3 2 20h20z', 'M12 9v5M12 17h.01'],
  close: ['M6 6l12 12M18 6L6 18'],
  plus: ['M12 5v14M5 12h14'],
  refresh: ['M20 12a8 8 0 1 1-3-6.2', 'M20 4v5h-5'],
  box: ['M3 8l9-5 9 5-9 5z', 'M3 8v8l9 5 9-5V8'],
  skip: ['M5 4l10 8-10 8z', 'M19 4v16'],
  bell: ['M18 8a6 6 0 1 0-12 0c0 7-3 9-3 9h18s-3-2-3-9', 'M13.7 21a2 2 0 0 1-3.4 0'],
  sun: [
    'M12 16.2a4.2 4.2 0 1 0 0-8.4 4.2 4.2 0 0 0 0 8.4z',
    'M12 2.2v2.4M12 19.4v2.4M2.2 12h2.4M19.4 12h2.4',
    'M4.9 4.9l1.7 1.7M17.4 17.4l1.7 1.7M19.1 4.9l-1.7 1.7M6.6 17.4l-1.7 1.7',
  ],
  moon: ['M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z'],
  gear: [
    'M12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7z',
    'M4 12h2M18 12h2M12 4v2M12 18v2',
    'M6.3 6.3l1.4 1.4M16.3 16.3l1.4 1.4M6.3 17.7l1.4-1.4M16.3 7.7l1.4-1.4',
  ],
}

const paths = computed(() => icons[props.name] ?? [])
</script>
