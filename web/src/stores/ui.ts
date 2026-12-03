import { reactive } from 'vue'

export type ThemeMode = 'light' | 'dark' | 'auto'
export type ToastKind = 'info' | 'ok' | 'error'

export interface Toast {
  id: number
  text: string
  kind: ToastKind
}

const THEME_KEY = 'medcare.theme'
const PALETTE_KEY = 'medcare.palette'

let seq = 0

export const ui = reactive({
  toasts: [] as Toast[],
  theme: ((localStorage.getItem(THEME_KEY) as ThemeMode) || 'auto') as ThemeMode,
  palette: localStorage.getItem(PALETTE_KEY) || 'warm',

  toast(text: string, kind: ToastKind = 'info') {
    const id = ++seq
    this.toasts.push({ id, text, kind })
    window.setTimeout(() => this.dismiss(id), kind === 'error' ? 5000 : 3000)
    return id
  },

  dismiss(id: number) {
    const i = this.toasts.findIndex((t) => t.id === id)
    if (i >= 0) this.toasts.splice(i, 1)
  },

  setTheme(mode: ThemeMode) {
    this.theme = mode
    localStorage.setItem(THEME_KEY, mode)
    applyTheme()
  },

  setPalette(p: string) {
    this.palette = p
    localStorage.setItem(PALETTE_KEY, p)
    applyTheme()
  },
})

function resolveTheme(): 'light' | 'dark' {
  if (ui.theme !== 'auto') return ui.theme
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function applyTheme() {
  const root = document.documentElement
  root.dataset.theme = resolveTheme()
  root.dataset.palette = ui.palette
}

export function initTheme() {
  applyTheme()
  // 跟随系统：系统切换时自动跟随
  window
    .matchMedia('(prefers-color-scheme: dark)')
    .addEventListener('change', () => {
      if (ui.theme === 'auto') applyTheme()
    })
}
